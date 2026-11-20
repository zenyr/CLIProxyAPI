package quotaquery

import (
	"context"
	"net/http"
	"strconv"
	"time"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

const readSpacing = 5 * time.Second

type readLane struct {
	changed        chan struct{}
	busy           bool
	creditsWaiting int
	waiters        int
	lastCredit     bool
	finished       time.Time
	cooldown       time.Time
	rateLimits     int
}

func (l *readLane) notify() {
	close(l.changed)
	l.changed = make(chan struct{})
}

func (s *Service) coordinatedRead(ctx context.Context, key string, credit bool, fetch func() (Result, error)) (Result, error) {
	s.readMu.Lock()
	lane := s.reads[key]
	if lane == nil {
		if len(s.reads) >= 1000 {
			for id, other := range s.reads {
				if !other.busy && other.waiters == 0 && s.now().After(other.finished.Add(readSpacing)) && s.now().After(other.cooldown) {
					delete(s.reads, id)
					break
				}
			}
		}
		if len(s.reads) >= 1000 {
			s.readMu.Unlock()
			return Result{}, ErrUnavailable
		}
		lane = &readLane{changed: make(chan struct{})}
		s.reads[key] = lane
	}
	lane.waiters++
	if credit {
		lane.creditsWaiting++
		lane.notify()
	}
	defer func() {
		s.readMu.Lock()
		lane.waiters--
		if credit {
			lane.creditsWaiting--
			lane.notify()
		}
		s.readMu.Unlock()
	}()
	for {
		now := s.now()
		if err := ctx.Err(); err != nil {
			s.readMu.Unlock()
			return Result{}, err
		}
		if now.Before(lane.cooldown) {
			retryAt := lane.cooldown
			s.readMu.Unlock()
			return Result{Status: http.StatusTooManyRequests, RetryAt: retryAt, coordinatedCooldown: true, Header: http.Header{"Retry-After": []string{strconv.FormatInt(int64((retryAt.Sub(now)+time.Second-1)/time.Second), 10)}}}, nil
		}
		var delay time.Duration
		if !lane.busy && (credit || lane.creditsWaiting == 0) {
			if credit != lane.lastCredit {
				delay = lane.finished.Add(readSpacing).Sub(now)
			}
			if delay <= 0 {
				lane.busy = true
				s.readMu.Unlock()
				defer func() {
					s.readMu.Lock()
					lane.busy = false
					lane.finished = s.now()
					lane.lastCredit = credit
					lane.notify()
					s.readMu.Unlock()
				}()
				result, err := s.runRead(ctx, fetch)
				s.readMu.Lock()
				now = s.now()
				switch result.Status {
				case http.StatusTooManyRequests:
					lane.rateLimits++
					delay := min(5*time.Minute*time.Duration(1<<min(lane.rateLimits-1, 2)), 15*time.Minute)
					lane.cooldown = now.Add(max(delay, retryAfter(result.Header.Get("Retry-After"), now)))
					result.RetryAt = lane.cooldown
					result.coordinatedCooldown = true
					result.Header = result.Header.Clone()
					if result.Header == nil {
						result.Header = make(http.Header)
					}
					result.Header.Set("Retry-After", strconv.FormatInt(int64((lane.cooldown.Sub(now)+time.Second-1)/time.Second), 10))
				case http.StatusOK:
					lane.rateLimits = 0
				}
				s.readMu.Unlock()
				return result, err
			}
		}
		changed := lane.changed
		s.readMu.Unlock()
		if err := waitRead(ctx, s.ctx, changed, delay); err != nil {
			return Result{}, err
		}
		s.readMu.Lock()
	}
}

func (s *Service) runRead(ctx context.Context, fetch func() (Result, error)) (result Result, err error) {
	select {
	case s.gate <- struct{}{}:
		defer func() {
			<-s.gate
			if recover() != nil {
				err = ErrUnavailable
			}
		}()
		if err = ctx.Err(); err != nil {
			return Result{}, err
		}
		return fetch()
	case <-ctx.Done():
		return Result{}, ctx.Err()
	case <-s.ctx.Done():
		return Result{}, ErrUnavailable
	}
}

func waitRead(ctx, service context.Context, changed <-chan struct{}, delay time.Duration) error {
	var ready <-chan time.Time
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		ready = timer.C
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-service.Done():
		return ErrUnavailable
	case <-changed:
		return nil
	case <-ready:
		return nil
	}
}

func (s *Service) CreditRead(ctx context.Context, id string, validate func(*coreauth.Auth) bool, fetch Fetch) (Result, error) {
	auth, key, err := s.resolve(id)
	if err != nil {
		return Result{}, err
	}
	if !validate(auth) {
		return Result{}, ErrCredential
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Result{}, ErrUnavailable
	}
	s.calls.Add(1)
	s.mu.Unlock()
	defer s.calls.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	return s.coordinatedRead(ctx, key, true, func() (Result, error) {
		auth, current, err := s.resolve(id)
		if err != nil || current != key || !validate(auth) {
			return Result{}, ErrCredential
		}
		result, err := fetch(ctx, auth)
		after, current, check := s.resolve(id)
		if check != nil || current != key || !sameReadCredential(auth, after) {
			return result, ErrCredential
		}
		return result, err
	})
}

func sameReadCredential(a, b *coreauth.Auth) bool {
	at, _ := a.Metadata["access_token"].(string)
	bt, _ := b.Metadata["access_token"].(string)
	return at == bt
}
