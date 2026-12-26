package store

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
)

// ErrBufferFull means the store is not keeping up; callers should ask the
// client to retry later.
var ErrBufferFull = errors.New("ingest buffer is full")

// Batcher groups rows into large inserts, which ClickHouse needs to avoid
// creating one data part per event. Rows stay buffered while ClickHouse is
// down; once the buffer is full, Add refuses new rows instead of losing old ones.
type Batcher[T any] struct {
	name  string
	cfg   config.Batch
	flush func(context.Context, []T) error

	mu     sync.Mutex
	buf    []T
	closed bool

	wake chan struct{}
	stop chan struct{}
	done chan struct{}

	written  atomic.Uint64
	rejected atomic.Uint64
	failures atomic.Uint64
}

type BatcherStats struct {
	Name     string
	Buffered int
	Written  uint64
	Rejected uint64
	Failures uint64
}

func NewBatcher[T any](name string, cfg config.Batch, flush func(context.Context, []T) error) *Batcher[T] {
	b := &Batcher[T]{
		name: name, cfg: cfg, flush: flush,
		wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}),
	}
	go b.run()
	return b
}

// Add accepts all items or none of them.
func (b *Batcher[T]) Add(items ...T) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.buf)+len(items) > b.cfg.MaxBuffered {
		b.rejected.Add(uint64(len(items)))
		return ErrBufferFull
	}
	b.buf = append(b.buf, items...)
	if len(b.buf) >= b.cfg.Size {
		select {
		case b.wake <- struct{}{}:
		default:
		}
	}
	return nil
}

func (b *Batcher[T]) Stats() BatcherStats {
	b.mu.Lock()
	n := len(b.buf)
	b.mu.Unlock()
	return BatcherStats{b.name, n, b.written.Load(), b.rejected.Load(), b.failures.Load()}
}

// Close stops accepting rows and writes what is buffered, until ctx expires.
func (b *Batcher[T]) Close(ctx context.Context) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()
	close(b.stop)
	<-b.done

	for {
		more, err := b.flushOnce(ctx)
		if err == nil && !more {
			return nil
		}
		if err != nil {
			select {
			case <-ctx.Done():
				slog.Error("rows lost at shutdown", "table", b.name, "rows", b.Stats().Buffered)
				return err
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}

func (b *Batcher[T]) run() {
	defer close(b.done)
	ticker := time.NewTicker(b.cfg.FlushInterval)
	defer ticker.Stop()
	backoff := time.Duration(0)
	for {
		select {
		case <-b.stop:
			return
		case <-ticker.C:
		case <-b.wake:
		}
		for more := true; more; {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			var err error
			more, err = b.flushOnce(ctx)
			cancel()
			if err == nil {
				backoff = 0
				select {
				case <-b.stop:
					return
				default:
				}
				continue
			}
			backoff = min(max(backoff*2, 500*time.Millisecond), 15*time.Second)
			slog.Error("batch insert failed, will retry", "table", b.name, "retry_in", backoff.String(), "error", err)
			select {
			case <-b.stop:
				return
			case <-time.After(backoff):
			}
			more = true
		}
	}
}

// flushOnce writes one batch and reports whether a full batch is still waiting.
// Rows leave the buffer only after they are stored. Only one goroutine calls
// it at a time (run, then Close), so the front of the buffer is stable.
func (b *Batcher[T]) flushOnce(ctx context.Context) (more bool, err error) {
	b.mu.Lock()
	n := min(len(b.buf), b.cfg.Size)
	batch := b.buf[:n:n]
	b.mu.Unlock()
	if n == 0 {
		return false, nil
	}
	if err := b.flush(ctx, batch); err != nil {
		b.failures.Add(1)
		return true, err
	}
	b.written.Add(uint64(n))
	b.mu.Lock()
	defer b.mu.Unlock()
	// Copy the remainder so the flushed rows can be garbage collected.
	b.buf = append([]T(nil), b.buf[n:]...)
	return len(b.buf) >= b.cfg.Size || (b.closed && len(b.buf) > 0), nil
}
