package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/silirim/vodmax/internal/store"
)

// The scheduler's tick and a request can look for due recordings at the
// same moment: each recording starts once, and a deletion meanwhile
// leaves nothing running.
func TestDueRecordingStartsOnce(t *testing.T) {
	s, _, ids := conflictService(t)
	parent, stop := context.WithCancel(context.Background())
	defer stop()
	// The recorder without its ticker, so only this test starts recordings.
	s.rec.dir, s.rec.running, s.rec.ctx = t.TempDir(), map[int64]*activeRec{}, parent
	ctx := context.Background()
	for i := range 15 {
		now := time.Now().Unix()
		id, err := s.st.AddRecording(ctx, store.Recording{ItemID: ids["c1"], GroupKey: "c1", Channel: "c1", Title: "x", Start: now - 1, Stop: now + 3600})
		if err != nil {
			t.Fatal(err)
		}
		seen := make(chan *activeRec, 200)
		watch := make(chan struct{})
		var watching, wg sync.WaitGroup
		watching.Add(1)
		go func() {
			defer watching.Done()
			var last *activeRec
			for {
				s.rec.mu.Lock()
				a := s.rec.running[id]
				s.rec.mu.Unlock()
				if a != nil && a != last {
					last = a
					seen <- a
				}
				select {
				case <-watch:
					return
				default:
					time.Sleep(10 * time.Microsecond)
				}
			}
		}()
		for range 4 {
			wg.Add(1)
			go func() { defer wg.Done(); s.scheduleDue(ctx) }()
		}
		wg.Wait()
		time.Sleep(time.Millisecond)
		close(watch)
		watching.Wait()
		if len(seen) != 1 {
			t.Fatalf("run %d: started %d times", i, len(seen))
		}
		if err := s.DeleteRecording(ctx, id); err != nil {
			t.Fatal(err)
		}
		s.rec.mu.Lock()
		left := len(s.rec.running)
		s.rec.mu.Unlock()
		if left != 0 {
			t.Fatalf("run %d: still running after the deletion", i)
		}
	}
}
