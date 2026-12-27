package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	// ExtraContent carries provider metadata (Gemini thought_signature);
	// it must be echoed back verbatim or the follow-up call fails.
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// chatCompletion performs one non-streaming OpenAI-compatible request
// against the randamu gateway, attributed to the current user.
func (s *Server) chatCompletion(ctx context.Context, uid string, settings AgentSettings, messages []chatMessage, tools []toolDef) (string, []toolCall, error) {
	body := map[string]any{
		"model":       settings.Model,
		"messages":    messages,
		"max_tokens":  settings.MaxTokens,
		"temperature": settings.Temperature,
		"stream":      false,
	}
	if len(tools) > 0 {
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}
	endpoint := llmBaseFor(s.cfg.LLMBase, settings.Provider) + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", nil, fmt.Errorf("llm request build failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.cfg.LLMKey)
	req.Header.Set("X-User-ID", uid)
	resp, err := s.llm.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		return "", nil, fmt.Errorf("llm request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", nil, fmt.Errorf("llm read failed")
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("llm status %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content   json.RawMessage `json:"content"`
				ToolCalls []toolCall      `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", nil, fmt.Errorf("llm invalid response")
	}
	msg := out.Choices[0].Message
	return decodeMessageContent(msg.Content), msg.ToolCalls, nil
}

// decodeMessageContent accepts string content or an array of text parts.
func decodeMessageContent(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// runAgent executes the tool-calling loop for one user turn and returns the
// final assistant reply and the names of tools that were used.
func (s *Server) runAgent(ctx context.Context, uid, ws string, settings AgentSettings, history []Turn, userMessage string) (string, []string, error) {
	messages := make([]chatMessage, 0, 8+len(history)*2)
	messages = append(messages, chatMessage{Role: "system", Content: agentsMD})
	for _, t := range history {
		messages = append(messages,
			chatMessage{Role: "user", Content: t.Message},
			chatMessage{Role: "assistant", Content: t.Reply},
		)
	}
	messages = append(messages, chatMessage{Role: "user", Content: userMessage})
	tools := availableTools(settings)
	used := make([]string, 0, 4)

	for i := 0; i < settings.Iterations; i++ {
		content, calls, err := s.chatCompletion(ctx, uid, settings, messages, tools)
		if err != nil {
			return "", nil, err
		}
		if len(calls) == 0 {
			return strings.TrimSpace(content), used, nil
		}
		var assistantContent any
		if content != "" {
			assistantContent = content
		}
		messages = append(messages, chatMessage{Role: "assistant", Content: assistantContent, ToolCalls: calls})
		for _, c := range calls {
			if ctx.Err() != nil {
				return "", nil, ctx.Err()
			}
			args := map[string]any{}
			if strings.TrimSpace(c.Function.Arguments) != "" {
				_ = json.Unmarshal([]byte(c.Function.Arguments), &args)
			}
			result := s.executeTool(ctx, uid, ws, c.Function.Name, args)
			if ctx.Err() != nil {
				return "", nil, ctx.Err()
			}
			used = append(used, c.Function.Name)
			messages = append(messages, chatMessage{Role: "tool", Content: result, ToolCallID: c.ID})
		}
	}
	return "", nil, fmt.Errorf("tool iteration limit exceeded")
}
