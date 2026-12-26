package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
)

type sink struct {
	mu      sync.Mutex
	rows    []int
	batches int
	fail    bool
}

func (s *sink) flush(_ context.Context, rows []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("down")
	}
	s.rows = append(s.rows, rows...)
	s.batches++
	return nil
}

func TestBatcherWritesEveryRowOnceInOrder(t *testing.T) {
	s := &sink{}
	b := NewBatcher("t", config.Batch{Size: 10, FlushInterval: time.Millisecond, MaxBuffered: 10000}, s.flush)
	for i := range 1003 {
		if err := b.Add(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.rows) != 1003 {
		t.Fatalf("wrote %d rows, want 1003", len(s.rows))
	}
	for i, v := range s.rows {
		if v != i {
			t.Fatalf("row %d is %d", i, v)
		}
	}
}

func TestBatcherKeepsRowsDuringOutage(t *testing.T) {
	s := &sink{fail: true}
	b := NewBatcher("t", config.Batch{Size: 2, FlushInterval: time.Millisecond, MaxBuffered: 3}, s.flush)
	if err := b.Add(1, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(4); !errors.Is(err, ErrBufferFull) {
		t.Fatalf("got %v, want ErrBufferFull", err)
	}
	time.Sleep(20 * time.Millisecond)
	s.mu.Lock()
	s.fail = false
	s.mu.Unlock()
	if err := b.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.rows) != 3 || b.Stats().Rejected != 1 {
		t.Fatalf("rows=%v stats=%+v", s.rows, b.Stats())
	}
	if err := b.Add(5); err == nil {
		t.Fatal("Add after Close must fail")
	}
}
