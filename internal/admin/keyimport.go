package admin

import (
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/store"
)

const (
	maxImportBytes   = 1 << 20 // 1 MiB
	maxImportEntries = 1000
	maxImportErrors  = 50
	maxImportKeyLen  = 4096
)

type importError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type parsedKey struct {
	ProviderID  uuid.UUID
	APIKey      string
	Label       string
	DailyTokens int64
}

type importResult struct {
	Imported   int           `json:"imported"`
	Duplicates int           `json:"duplicates"`
	Failed     int           `json:"failed"`
	Errors     []importError `json:"errors"`
}

// exportUpstreamKeys streams every pooled key (optionally filtered by
// provider_id) as a CSV that can be re-imported. It is the only endpoint that
// returns decrypted provider keys, so it is admin-only and never cached.
func (h *Handler) exportUpstreamKeys(w http.ResponseWriter, r *http.Request) {
	var providerID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("provider_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "provider_id must be a UUID")
			return
		}
		providerID = &id
	}
	keys, err := h.store.ListUpstreamKeyExport(r.Context(), providerID)
	if err != nil {
		h.internal(w, "export upstream keys", err)
		return
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"provider", "provider_id", "api_key", "label", "daily_tokens", "fingerprint", "status", "owner_user_id", "created_at"})
	for _, k := range keys {
		plain, err := h.box.Decrypt(k.Ciphertext)
		if err != nil {
			h.internal(w, "decrypt upstream key for export", err)
			return
		}
		owner := ""
		if k.OwnerUserID != nil {
			owner = k.OwnerUserID.String()
		}
		_ = cw.Write([]string{
			csvText(k.ProviderName), k.ProviderID.String(), string(plain), csvText(k.Label),
			strconv.FormatInt(k.DailyTokens, 10), k.Fingerprint, string(k.Status), owner,
			k.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		h.internal(w, "write upstream keys csv", err)
		return
	}
	h.log.Info("upstream keys exported", "count", len(keys))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=randamu-upstream-keys-%s.csv", time.Now().UTC().Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// csvText neutralizes spreadsheet formula prefixes in free-text fields. The
// api_key column is left byte-exact so exported files stay importable.
func csvText(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// importUpstreamKeys accepts a batch of provider keys as txt, csv or json.
// Each entry is validated and stored the same way as a single admin-created
// key: encrypted, fingerprinted and duplicate-checked. Errors never echo the
// submitted credential.
func (h *Handler) importUpstreamKeys(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes+64<<10)
	var body struct {
		Format     string `json:"format"`
		ProviderID string `json:"provider_id"`
		Content    string `json:"content"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpapi.WriteError(w, http.StatusRequestEntityTooLarge, "import file is too large (max 1 MiB)")
			return
		}
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.Content) > maxImportBytes {
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, "import file is too large (max 1 MiB)")
		return
	}
	var defaultProvider *uuid.UUID
	if raw := strings.TrimSpace(body.ProviderID); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "provider_id must be a UUID")
			return
		}
		defaultProvider = &id
	}
	providers, err := h.store.ListProviders(r.Context())
	if err != nil {
		h.internal(w, "list providers for import", err)
		return
	}
	items, parseErrs, fatalErr := parseImportKeys(body.Format, body.Content, defaultProvider, providers)
	if fatalErr != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fatalErr.Error())
		return
	}
	if len(items) > maxImportEntries {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Sprintf("too many keys in one import (max %d)", maxImportEntries))
		return
	}
	if len(items) == 0 && len(parseErrs) == 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "no keys found in import")
		return
	}

	result := importResult{Errors: parseErrs}
	for _, item := range items {
		ciphertext, err := h.box.Encrypt([]byte(item.APIKey))
		if err != nil {
			h.internal(w, "encrypt imported upstream key", err)
			return
		}
		fingerprint := hex.EncodeToString(authkey.Hash(item.APIKey))
		_, err = h.store.CreateUpstreamKey(r.Context(), item.ProviderID, nil, item.Label, ciphertext, fingerprint, item.DailyTokens, "")
		switch {
		case errors.Is(err, store.ErrConflict):
			result.Duplicates++
		case errors.Is(err, store.ErrNotFound):
			result.addError("provider not found")
		case err != nil:
			h.log.Error("import upstream key", "error", err)
			result.addError("could not save key")
		default:
			result.Imported++
		}
	}
	result.Failed = result.Duplicates + len(result.Errors)
	h.log.Info("upstream key import finished", "imported", result.Imported, "duplicates", result.Duplicates, "failed", len(result.Errors))
	httpapi.WriteJSON(w, http.StatusOK, result)
}

func (r *importResult) addError(msg string) {
	if len(r.Errors) >= maxImportErrors {
		return
	}
	r.Errors = append(r.Errors, importError{Message: msg})
}

// parseImportKeys parses txt/csv/json content (or auto-detects the format).
// Row numbers are 1-based lines in the source text where available.
func parseImportKeys(format, content string, defaultProvider *uuid.UUID, providers []domain.Provider) ([]parsedKey, []importError, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	content = strings.TrimPrefix(content, "\ufeff")
	if strings.TrimSpace(content) == "" {
		return nil, nil, errors.New("content is empty")
	}
	if format == "" || format == "auto" {
		format = detectImportFormat(content)
	}
	switch format {
	case "txt", "text", "list":
		return parseTXT(content, defaultProvider, providers)
	case "csv", "tsv":
		return parseCSV(content, providers)
	case "json", "jsonl", "ndjson":
		return parseJSON(content, providers)
	default:
		return nil, nil, fmt.Errorf("unsupported format %q: use txt, csv or json", format)
	}
}

func detectImportFormat(content string) string {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		return "json"
	}
	first := trimmed
	if i := strings.IndexByte(trimmed, '\n'); i >= 0 {
		first = trimmed[:i]
	}
	lower := strings.ToLower(first)
	if strings.ContainsAny(first, ",;\t") && (strings.Contains(lower, "api_key") || strings.Contains(lower, "key") && strings.Contains(lower, "provider")) {
		return "csv"
	}
	return "txt"
}

func parseTXT(content string, defaultProvider *uuid.UUID, providers []domain.Provider) ([]parsedKey, []importError, error) {
	if defaultProvider == nil {
		return nil, nil, errors.New("provider_id is required for txt import")
	}
	if _, ok := providerByID(providers, *defaultProvider); !ok {
		return nil, nil, errors.New("provider_id does not match an existing provider")
	}
	var items []parsedKey
	var errs []importError
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key := line
		if p := strings.Index(line, ":"); p > 0 {
			// Allow "provider_id:key" or "provider:key" lines.
			ref := strings.TrimSpace(line[:p])
			candidate := strings.TrimSpace(line[p+1:])
			if candidate != "" && resolveProvider(ref, providers) != uuid.Nil {
				key = candidate
			}
		}
		if msg := validateKey(key); msg != "" {
			errs = append(errs, importError{Row: i + 1, Message: msg})
			continue
		}
		items = append(items, parsedKey{ProviderID: *defaultProvider, APIKey: key})
	}
	return items, errs, nil
}

func parseCSV(content string, providers []domain.Provider) ([]parsedKey, []importError, error) {
	cr := csv.NewReader(strings.NewReader(content))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true
	if first := firstLine(content); first != "" {
		cr.Comma = detectDelimiter(first)
	}
	records, err := cr.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("invalid csv: %v", err)
	}
	if len(records) == 0 {
		return nil, nil, errors.New("csv is empty")
	}
	header := normalizeHeader(records[0])
	var providerCol, keyCol, labelCol, tokensCol = -1, -1, -1, -1
	for i, h := range header {
		switch h {
		case "provider_id", "provider", "provider_name":
			if providerCol < 0 {
				providerCol = i
			}
		case "api_key", "key", "token", "secret":
			if keyCol < 0 {
				keyCol = i
			}
		case "label", "name", "title":
			if labelCol < 0 {
				labelCol = i
			}
		case "daily_tokens", "daily_tokens_override", "tokens":
			if tokensCol < 0 {
				tokensCol = i
			}
		}
	}
	if keyCol < 0 {
		return nil, nil, errors.New("csv header must contain an api_key column (provider_id or provider, api_key, optional label and daily_tokens)")
	}
	var items []parsedKey
	var errs []importError
	for rowIdx, rec := range records[1:] {
		rowNum := rowIdx + 2
		if isBlankRecord(rec) {
			continue
		}
		item, msg := buildItem(rec, providerCol, keyCol, labelCol, tokensCol, providers)
		if msg != "" {
			errs = append(errs, importError{Row: rowNum, Message: msg})
			continue
		}
		items = append(items, item)
	}
	return items, errs, nil
}

func parseJSON(content string, providers []domain.Provider) ([]parsedKey, []importError, error) {
	trimmed := strings.TrimSpace(content)
	var rawRecords []json.RawMessage
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rawRecords); err != nil {
			return nil, nil, fmt.Errorf("invalid json array: %v", err)
		}
	} else if strings.HasPrefix(trimmed, "{") {
		var envelope struct {
			Keys *[]json.RawMessage `json:"keys"`
		}
		if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil && envelope.Keys != nil {
			rawRecords = *envelope.Keys
		} else {
			// Try single object or JSON Lines.
			if err := json.Unmarshal([]byte(trimmed), &rawRecords); err != nil || len(rawRecords) == 0 {
				rawRecords = nil
				for i, line := range strings.Split(trimmed, "\n") {
					line = strings.TrimSpace(line)
					if line == "" {
						continue
					}
					if !strings.HasPrefix(line, "{") {
						return nil, nil, fmt.Errorf("invalid json on line %d", i+1)
					}
					rawRecords = append(rawRecords, json.RawMessage(line))
				}
			}
		}
	} else {
		return nil, nil, errors.New("json must be an array of objects, {\"keys\":[...]} or JSON Lines")
	}

	var items []parsedKey
	var errs []importError
	for i, raw := range rawRecords {
		var obj struct {
			ProviderID  string          `json:"provider_id"`
			Provider    string          `json:"provider"`
			ProviderNam string          `json:"provider_name"`
			APIKey      string          `json:"api_key"`
			Key         string          `json:"key"`
			Label       string          `json:"label"`
			Name        string          `json:"name"`
			DailyTokens json.RawMessage `json:"daily_tokens"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil {
			errs = append(errs, importError{Row: i + 1, Message: "invalid object"})
			continue
		}
		item := parsedKey{Label: strings.TrimSpace(obj.Label)}
		if item.Label == "" {
			item.Label = strings.TrimSpace(obj.Name)
		}
		item.APIKey = strings.TrimSpace(obj.APIKey)
		if item.APIKey == "" {
			item.APIKey = strings.TrimSpace(obj.Key)
		}
		ref := strings.TrimSpace(obj.ProviderID)
		if ref == "" {
			ref = strings.TrimSpace(obj.Provider)
		}
		if ref == "" {
			ref = strings.TrimSpace(obj.ProviderNam)
		}
		if ref == "" {
			errs = append(errs, importError{Row: i + 1, Message: "provider_id or provider is required"})
			continue
		}
		item.ProviderID = resolveProvider(ref, providers)
		if item.ProviderID == uuid.Nil {
			errs = append(errs, importError{Row: i + 1, Message: "unknown provider"})
			continue
		}
		if len(obj.DailyTokens) > 0 {
			rawT := strings.Trim(strings.TrimSpace(string(obj.DailyTokens)), "\"")
			if rawT != "" && rawT != "null" {
				n, err := strconv.ParseInt(rawT, 10, 64)
				if err != nil || n < 0 {
					errs = append(errs, importError{Row: i + 1, Message: "daily_tokens must be a non-negative integer"})
					continue
				}
				item.DailyTokens = n
			}
		}
		if msg := validateKey(item.APIKey); msg != "" {
			errs = append(errs, importError{Row: i + 1, Message: msg})
			continue
		}
		if len([]rune(item.Label)) > maxKeyLabelRunes {
			errs = append(errs, importError{Row: i + 1, Message: "label is too long"})
			continue
		}
		items = append(items, item)
	}
	return items, errs, nil
}

const maxKeyLabelRunes = 100

func buildItem(rec []string, providerCol, keyCol, labelCol, tokensCol int, providers []domain.Provider) (parsedKey, string) {
	field := func(i int) string {
		if i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	ref := field(providerCol)
	if ref == "" {
		return parsedKey{}, "provider_id or provider is required"
	}
	item := parsedKey{
		ProviderID: resolveProvider(ref, providers),
		APIKey:     field(keyCol),
		Label:      field(labelCol),
	}
	if item.ProviderID == uuid.Nil {
		return parsedKey{}, "unknown provider"
	}
	if msg := validateKey(item.APIKey); msg != "" {
		return parsedKey{}, msg
	}
	if len([]rune(item.Label)) > maxKeyLabelRunes {
		return parsedKey{}, "label is too long"
	}
	if raw := field(tokensCol); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return parsedKey{}, "daily_tokens must be a non-negative integer"
		}
		item.DailyTokens = n
	}
	return item, ""
}

func validateKey(key string) string {
	if key == "" {
		return "api_key is required"
	}
	if len(key) > maxImportKeyLen {
		return "api_key is too long"
	}
	if strings.ContainsAny(key, "\r\n\t ") {
		return "api_key contains whitespace"
	}
	return ""
}

func resolveProvider(ref string, providers []domain.Provider) uuid.UUID {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return uuid.Nil
	}
	if id, err := uuid.Parse(ref); err == nil {
		if _, ok := providerByID(providers, id); ok {
			return id
		}
	}
	for _, p := range providers {
		if strings.EqualFold(p.Name, ref) || strings.EqualFold(string(p.Kind), ref) {
			return p.ID
		}
	}
	return uuid.Nil
}

func providerByID(providers []domain.Provider, id uuid.UUID) (domain.Provider, bool) {
	for _, p := range providers {
		if p.ID == id {
			return p, true
		}
	}
	return domain.Provider{}, false
}

func normalizeHeader(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		c = strings.ToLower(strings.TrimSpace(c))
		c = strings.NewReplacer(" ", "_", "-", "_").Replace(c)
		out[i] = c
	}
	return out
}

func detectDelimiter(line string) rune {
	counts := map[rune]int{',': strings.Count(line, ","), ';': strings.Count(line, ";"), '\t': strings.Count(line, "\t")}
	best, bestN := ',', -1
	for _, r := range []rune{',', ';', '\t'} {
		if counts[r] > bestN {
			best, bestN = r, counts[r]
		}
	}
	return best
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func isBlankRecord(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}
