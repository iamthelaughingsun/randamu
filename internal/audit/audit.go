// Package audit persists proxied request records asynchronously so that
// database latency never slows down the proxy.
package audit

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"randamu/internal/domain"
)

const (
	batchSize     = 100
	flushInterval = time.Second
	flushTimeout  = 5 * time.Second
)

var dropped atomic.Uint64

// Dropped returns entries lost to backpressure, shutdown or failed writes.
func Dropped() uint64 { return dropped.Load() }

// Store is the persistence dependency of the writer.
type Store interface {
	InsertAuditEntries(ctx context.Context, entries []domain.AuditEntry) error
}

// Writer buffers audit entries and writes them in batches.
type Writer struct {
	store Store
	log   *slog.Logger
	ch    chan domain.AuditEntry
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

// NewWriter returns a Writer with the given channel buffer. Run must be
// started before Close is called.
func NewWriter(store Store, log *slog.Logger, buffer int) *Writer {
	if buffer <= 0 {
		buffer = 1024
	}
	return &Writer{
		store: store,
		log:   log,
		ch:    make(chan domain.AuditEntry, buffer),
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
}

// Record enqueues one entry without blocking. Entries are dropped (and a
// warning logged) when the buffer is full or the writer is shutting down.
func (w *Writer) Record(entry domain.AuditEntry) {
	select {
	case <-w.stop:
		dropped.Add(1)
		w.log.Warn("audit writer stopped, dropping entry", "request_id", entry.RequestID)
		return
	default:
	}
	select {
	case w.ch <- entry:
	case <-w.stop:
		dropped.Add(1)
		w.log.Warn("audit writer stopped, dropping entry", "request_id", entry.RequestID)
	default:
		dropped.Add(1)
		w.log.Warn("audit buffer full, dropping entry", "request_id", entry.RequestID)
	}
}

// Run consumes entries until Close is called. It is intended to run in its
// own goroutine.
func (w *Writer) Run() {
	defer close(w.done)
	batch := make([]domain.AuditEntry, 0, batchSize)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
		if err := w.store.InsertAuditEntries(ctx, batch); err != nil {
			dropped.Add(uint64(len(batch)))
			w.log.Error("flush audit log", "error", err, "entries", len(batch))
		}
		cancel()
		batch = batch[:0]
	}

	for {
		select {
		case entry := <-w.ch:
			batch = append(batch, entry)
			if len(batch) >= batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-w.stop:
			// Drain whatever is buffered, then exit. Record never sends after
			// stop is closed without re-checking it, so no send can panic.
			for {
				select {
				case entry := <-w.ch:
					batch = append(batch, entry)
					if len(batch) >= batchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// Close stops accepting entries, flushes the remainder and waits for Run to
// finish. It is idempotent.
func (w *Writer) Close() {
	w.once.Do(func() { close(w.stop) })
	<-w.done
}
