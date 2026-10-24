package quotaquery

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func fixture(t *testing.T, fetch Fetch) (*Service, *coreauth.Manager) {
	t.Helper()
	m := coreauth.NewManager(nil, nil, nil)
	_, err := m.Register(t.Context(), &coreauth.Auth{ID: "a", Provider: "claude", FileName: "a.json", Status: coreauth.StatusActive, Metadata: map[string]any{"access_token": "secret", "account_uuid": "account", "expired": "2099-01-01T00:00:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(m, fetch)
	t.Cleanup(s.Close)
	return s, m
}

func TestSingleFlightSnapshotAndCache(t *testing.T) {
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	s, _ := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		calls.Add(1)
		close(entered)
		<-release
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	first, err := s.Snapshot("a")
	if err != nil || first.Status != 202 {
		t.Fatal(first, err)
	}
	<-entered
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			r, err := s.Get(t.Context(), "a")
			if err != nil || r.Status != 200 {
				t.Error(r, err)
			}
		})
	}
	close(release)
	wg.Wait()
	r, err := s.Snapshot("a")
	if err != nil || r.Status != 200 || !r.Cached || calls.Load() != 1 {
		t.Fatal(r, err, calls.Load())
	}
	r.Body[0] = 'x'
	next, _ := s.Snapshot("a")
	if !json.Valid(next.Body) {
		t.Fatal("cache mutated")
	}
}

func TestZeroRetryAfterUsesBoundedBackoff(t *testing.T) {
	var calls atomic.Int32
	s, _ := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		calls.Add(1)
		return Result{Status: 429, Header: http.Header{"Retry-After": {"0"}}}, nil
	})
	now := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for _, want := range []time.Duration{5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		r, err := s.Get(t.Context(), "a")
		if err != nil || r.Status != 429 || r.RetryAt.Sub(now) != want {
			t.Fatal(r, err, want)
		}
		before := calls.Load()
		cached, err := s.Snapshot("a")
		if err != nil || cached.Status != 429 || calls.Load() != before {
			t.Fatal(cached, err)
		}
		now = now.Add(want)
	}
}

func TestCloseCancelsAndJoins(t *testing.T) {
	entered, exited := make(chan struct{}), make(chan struct{})
	s, _ := fixture(t, func(ctx context.Context, _ *coreauth.Auth) (Result, error) {
		close(entered)
		<-ctx.Done()
		close(exited)
		return Result{}, ctx.Err()
	})
	s.Snapshot("a")
	<-entered
	s.Close()
	select {
	case <-exited:
	default:
		t.Fatal("fetch remained active")
	}
	if _, err := s.Snapshot("a"); err != ErrUnavailable {
		t.Fatal(err)
	}
}

func TestRejectedCredentialNeverFetches(t *testing.T) {
	for _, mutate := range []func(*coreauth.Auth){
		func(a *coreauth.Auth) { a.Disabled = true },
		func(a *coreauth.Auth) { a.Provider = "codex" },
		func(a *coreauth.Auth) { a.Metadata["expired"] = "2000-01-01T00:00:00Z" },
		func(a *coreauth.Auth) { a.Metadata["api_key"] = "key" },
	} {
		s, m := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
			t.Error("unexpected fetch")
			return Result{}, nil
		})
		a, _ := m.GetByID("a")
		mutate(a)
		m.Update(t.Context(), a)
		if _, err := s.Snapshot("a"); err != ErrCredential {
			t.Fatal(err)
		}
	}
}

func TestUsageWindowsDropsPrivateFields(t *testing.T) {
	projected, err := UsageWindows(json.RawMessage(`{"email":"private","access_token":"secret","five_hour":{"utilization":5,"resets_at":"2026-10-24T00:00:00Z","account_id":"private"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]map[string]any
	if json.Unmarshal(projected, &result) != nil || len(result) != 1 || len(result["five_hour"]) != 2 {
		t.Fatal(string(projected))
	}
}

func TestUsageProjectionPreservesMissingVersusNullReset(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		present bool
	}{
		{`{"five_hour":{"utilization":0}}`, false},
		{`{"five_hour":{"utilization":0,"resets_at":null}}`, true},
	} {
		projected, err := UsageWindows(json.RawMessage(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]map[string]json.RawMessage
		json.Unmarshal(projected, &fields)
		_, present := fields["five_hour"]["resets_at"]
		if present != tc.present {
			t.Fatal(string(projected))
		}
	}
}

func TestAliasesShareCacheButAccountReplacementDoesNot(t *testing.T) {
	var calls atomic.Int32
	s, m := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		calls.Add(1)
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	if _, err := s.Get(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	alias, _ := m.GetByID("a")
	alias.ID = "alias"
	alias.FileName = "alias.json"
	alias.Index = ""
	if _, err := m.Register(t.Context(), alias); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(t.Context(), "alias"); err != nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	replaced, _ := m.GetByID("a")
	replaced.Metadata["account_uuid"] = "replacement"
	if _, err := m.Update(t.Context(), replaced); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(t.Context(), "a"); err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
}

func TestCallerCancellationLeavesSharedFlightAvailable(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s, _ := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		close(entered)
		<-release
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	s.Snapshot("a")
	<-entered
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Get(ctx, "a"); err != context.Canceled {
		t.Fatal(err)
	}
	close(release)
	if r, err := s.Get(t.Context(), "a"); err != nil || r.Status != 200 {
		t.Fatal(r, err)
	}
}

func TestOrganizationsDoNotShareUsage(t *testing.T) {
	var calls atomic.Int32
	s, m := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		calls.Add(1)
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	a, _ := m.GetByID("a")
	a.Metadata["organization_uuid"] = "organization-a"
	m.Update(t.Context(), a)
	s.Get(t.Context(), "a")
	b, _ := m.GetByID("a")
	b.ID = "b"
	b.Index = ""
	b.FileName = "b.json"
	b.Metadata["organization_uuid"] = "organization-b"
	m.Register(t.Context(), b)
	if _, err := s.Get(t.Context(), "b"); err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
}

func TestExpiredEntriesCanBeEvictedAtCapacity(t *testing.T) {
	s, _ := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	s.mu.Lock()
	for i := range 1000 {
		s.entries[strconv.Itoa(i)] = &entry{until: time.Now().Add(-time.Minute)}
	}
	s.mu.Unlock()
	if _, err := s.Get(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	if len(s.entries) != 1000 {
		t.Fatal(len(s.entries))
	}
}

func TestFetchedAtRecordsRequestStart(t *testing.T) {
	var clock atomic.Int64
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	clock.Store(start.UnixNano())
	s, _ := fixture(t, func(context.Context, *coreauth.Auth) (Result, error) {
		clock.Store(start.Add(20 * time.Second).UnixNano())
		return Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	s.now = func() time.Time { return time.Unix(0, clock.Load()) }
	r, err := s.Get(t.Context(), "a")
	if err != nil || !r.At.Equal(start) {
		t.Fatal(r.At, err)
	}
}
