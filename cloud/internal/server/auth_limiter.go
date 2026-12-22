package server

import (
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
	s.loginMu.Lock()
	delete(s.loginAttempts, key)
	s.loginMu.Unlock()
}
