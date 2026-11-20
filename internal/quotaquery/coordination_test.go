package quotaquery

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestClaudeReadsShareRateLimitAcrossKinds(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	now := time.Unix(1700000000, 0)
	s.now = func() time.Time { return now }
	calls := 0
	throttled := func() (Result, error) {
		calls++
		return Result{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"600"}}}, nil
	}
	first, err := s.coordinatedRead(context.Background(), "same", true, throttled)
	if err != nil || first.Header.Get("Retry-After") != "600" {
		t.Fatal(first, err)
	}
	second, err := s.coordinatedRead(context.Background(), "same", false, throttled)
	if err != nil || calls != 1 || second.RetryAt != first.RetryAt {
		t.Fatal(second, err, calls)
	}
	_, err = s.coordinatedRead(context.Background(), "other", false, throttled)
	if err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	now = first.RetryAt
	third, err := s.coordinatedRead(context.Background(), "same", false, throttled)
	if err != nil || calls != 3 || third.RetryAt.Sub(now) != 10*time.Minute {
		t.Fatal(third, err, calls)
	}
}

func TestQueuedCreditReadTakesNextAccountSlot(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	lane := &readLane{busy: true, changed: make(chan struct{})}
	s.reads["same"] = lane
	queued := lane.changed
	order := make(chan string, 2)
	start := func(credit bool, name string) {
		go func() {
			_, _ = s.coordinatedRead(ctx, "same", credit, func() (Result, error) {
				order <- name
				return Result{}, nil
			})
		}()
	}
	start(false, "usage")
	start(true, "credit")
	select {
	case <-queued:
	case <-ctx.Done():
		t.Fatal("credit did not queue")
	}
	s.readMu.Lock()
	lane.busy = false
	lane.notify()
	s.readMu.Unlock()
	select {
	case first := <-order:
		if first != "credit" {
			t.Fatal(first)
		}
	case <-ctx.Done():
		t.Fatal("read did not start")
	}
	cancel()
}
