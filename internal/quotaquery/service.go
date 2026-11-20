// Package quotaquery shares read-only Claude quota requests across CPA callers.
package quotaquery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/ojson"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

const UsageURL = "https://api.anthropic.com/api/oauth/usage"
const MaxBody = 1 << 20

var ErrCredential = errors.New("quota_credential_unavailable")
var ErrUnavailable = errors.New("quota_service_unavailable")

type Result struct {
	AccountUUID         string
	OrganizationUUID    string
	Status              int
	Body                json.RawMessage
	Header              http.Header
	At                  time.Time
	RetryAt             time.Time
	Cached              bool
	coordinatedCooldown bool
}

type Fetch func(context.Context, *coreauth.Auth) (Result, error)

type entry struct {
	result Result
	until  time.Time
	flight chan struct{}
}

type Service struct {
	mu      sync.Mutex
	readMu  sync.Mutex
	reads   map[string]*readLane
	manager *coreauth.Manager
	fetch   Fetch
	now     func() time.Time
	entries map[string]*entry
	gate    chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	calls   sync.WaitGroup
	closed  bool
}

func New(manager *coreauth.Manager, fetch Fetch) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{manager: manager, fetch: fetch, now: time.Now, entries: make(map[string]*entry), reads: make(map[string]*readLane), gate: make(chan struct{}, 4), ctx: ctx, cancel: cancel}
}

func (s *Service) SetAuthManager(manager *coreauth.Manager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manager = manager
}

func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.calls.Wait()
}

// Snapshot starts at most one background refresh and never waits on network I/O.
func (s *Service) Snapshot(id string) (Result, error) {
	result, _, err := s.lookup(id)
	return result, err
}

func (s *Service) Get(ctx context.Context, id string) (Result, error) {
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		result, flight, err := s.lookup(id)
		if err != nil || flight == nil {
			return result, err
		}
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-s.ctx.Done():
			return Result{}, ErrUnavailable
		case <-flight:
		}
	}
}

func (s *Service) resolve(id string) (*coreauth.Auth, string, error) {
	s.mu.Lock()
	manager := s.manager
	closed := s.closed
	now := s.now()
	s.mu.Unlock()
	if closed || manager == nil {
		return nil, "", ErrUnavailable
	}
	a, ok := manager.GetByID(id)
	if !ok || a == nil || a.Provider != "claude" || a.Disabled || a.FileName == "" || strings.EqualFold(a.Attributes["runtime_only"], "true") {
		return nil, "", ErrCredential
	}
	for _, k := range []string{"api_key", "base_url"} {
		if _, ok := a.Metadata[k]; ok {
			return nil, "", ErrCredential
		}
		if a.Attributes[k] != "" {
			return nil, "", ErrCredential
		}
	}
	token, _ := a.Metadata["access_token"].(string)
	expiry, _ := a.Metadata["expired"].(string)
	at, err := time.Parse(time.RFC3339, expiry)
	if token == "" || strings.ContainsAny(token, "\r\n") || err != nil || !at.After(now.Add(time.Minute)) {
		return nil, "", ErrCredential
	}
	account, _ := a.Metadata["account_uuid"].(string)
	organization, _ := a.Metadata["organization_uuid"].(string)
	keyParts := []string{"claude", "auth", id}
	if account != "" {
		keyParts = []string{"claude", "account", organization, account}
	}
	keyBytes, _ := json.Marshal(keyParts)
	return a, string(keyBytes), nil
}

func (s *Service) lookup(id string) (Result, <-chan struct{}, error) {
	a, key, err := s.resolve(id)
	if err != nil {
		return Result{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Result{}, nil, ErrUnavailable
	}
	account, _ := a.Metadata["account_uuid"].(string)
	organization, _ := a.Metadata["organization_uuid"].(string)
	e := s.entries[key]
	if e == nil {
		if len(s.entries) >= 1000 {
			for oldKey, old := range s.entries {
				if old.flight == nil && !s.now().Before(old.until) {
					delete(s.entries, oldKey)
					break
				}
			}
			if len(s.entries) >= 1000 {
				return Result{}, nil, ErrUnavailable
			}
		}
		e = &entry{}
		s.entries[key] = e
	}
	if e.flight != nil {
		return Result{AccountUUID: account, OrganizationUUID: organization, Status: http.StatusAccepted, RetryAt: s.now().Add(15 * time.Second)}, e.flight, nil
	}
	if s.now().Before(e.until) {
		r := clone(e.result)
		r.AccountUUID = account
		r.OrganizationUUID = organization
		r.Cached = true
		return r, nil, nil
	}
	e.flight = make(chan struct{})
	s.calls.Add(1)
	go s.refresh(a.ID, key, e)
	return Result{AccountUUID: account, OrganizationUUID: organization, Status: http.StatusAccepted, RetryAt: s.now().Add(15 * time.Second)}, e.flight, nil
}

func (s *Service) refresh(id, key string, e *entry) {
	defer s.calls.Done()
	var r Result
	var started time.Time
	var err error
	select {
	case s.gate <- struct{}{}:
		func() {
			defer func() {
				<-s.gate
				if recover() != nil {
					err = ErrUnavailable
				}
			}()
			var current string
			_, current, err = s.resolve(id)
			if err == nil && current != key {
				err = ErrCredential
			}
			if err == nil {
				r, err = s.coordinatedRead(s.ctx, key, false, func() (Result, error) {
					currentAuth, currentKey, resolveErr := s.resolve(id)
					if resolveErr != nil || currentKey != key {
						return Result{}, ErrCredential
					}
					started = s.now()
					return s.fetch(s.ctx, currentAuth)
				})
			}
			_, current, check := s.resolve(id)
			if check != nil || current != key {
				err = ErrCredential
			}
		}()
	case <-s.ctx.Done():
		err = ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if err != nil {
		r = Result{Status: http.StatusBadGateway}
	}
	r.At = started
	if r.At.IsZero() {
		r.At = now
	}
	delay := 30 * time.Second
	if r.Status == http.StatusOK {
		if len(r.Body) > MaxBody || !ojson.ValidBytes(r.Body) {
			r = Result{Status: http.StatusBadGateway, At: r.At}
		} else {
			delay = time.Minute
		}
	}
	if r.coordinatedCooldown {
		delay = max(0, r.RetryAt.Sub(now))
	}
	if r.Status != http.StatusOK {
		r.Body = nil
		r.RetryAt = now.Add(delay)
	}
	e.result = clone(r)
	e.until = now.Add(delay)
	close(e.flight)
	e.flight = nil
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
		return time.Duration(min(seconds, 3600)) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, min(at.Sub(now), time.Hour))
	}
	return 0
}

func clone(r Result) Result {
	r.Body = append(json.RawMessage(nil), r.Body...)
	r.Header = r.Header.Clone()
	return r
}
