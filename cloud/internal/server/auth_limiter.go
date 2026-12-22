package server

import (
	"context"
	"strings"
	"time"
)

const (
	loginMaxFailures   = 5
	loginFailureWindow = 5 * time.Minute
)

type loginAttempt struct {
	First        time.Time
	Failures     int
	BlockedUntil time.Time
}

func (s *Server) loginAttemptKey(tenantUID, identifier string) string {
	return tenantUID + "\x00" + strings.ToLower(strings.TrimSpace(identifier))
}

func (s *Server) loginLocked(key string) bool {
	now := time.Now().UTC()
	if s.deps.Store != nil {
		state, err := s.deps.Store.GetRateLimitState(context.Background(), "login", key, now, loginFailureWindow)
		if err != nil {
			return false
		}
		return state.Blocked(now)
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	entry, ok := s.loginAttempts[key]
	if !ok {
		return false
	}
	if now.Before(entry.BlockedUntil) {
		return true
	}
	if now.Sub(entry.First) > loginFailureWindow || !entry.BlockedUntil.IsZero() {
		delete(s.loginAttempts, key)
	}
	return false
}

func (s *Server) recordLoginFailure(key string) {
	now := time.Now().UTC()
	if s.deps.Store != nil {
		_, _ = s.deps.Store.RecordRateLimitFailure(context.Background(), "login", key, now, loginFailureWindow, loginMaxFailures)
		return
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginAttempts == nil {
		s.loginAttempts = map[string]loginAttempt{}
	}
	for k, entry := range s.loginAttempts {
		if (!entry.BlockedUntil.IsZero() && now.After(entry.BlockedUntil)) || now.Sub(entry.First) > loginFailureWindow {
			delete(s.loginAttempts, k)
		}
	}
	entry := s.loginAttempts[key]
	if entry.First.IsZero() || now.Sub(entry.First) > loginFailureWindow {
		entry = loginAttempt{First: now}
	}
	entry.Failures++
	if entry.Failures >= loginMaxFailures {
		entry.BlockedUntil = now.Add(loginFailureWindow)
	}
	s.loginAttempts[key] = entry
}

func (s *Server) resetLoginAttempts(key string) {
	if s.deps.Store != nil {
		_ = s.deps.Store.ResetRateLimit(context.Background(), "login", key)
		return
	}
	s.loginMu.Lock()
	delete(s.loginAttempts, key)
	s.loginMu.Unlock()
}
