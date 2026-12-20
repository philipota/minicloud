package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"
)

type User struct {
	Subject  string   `json:"subject"`
	Username string   `json:"username"`
	Name     string   `json:"name,omitempty"`
	Email    string   `json:"email,omitempty"`
	Groups   []string `json:"groups"`
	IsAdmin  bool     `json:"is_admin"`
}

type Session struct {
	ID         string
	User       User
	CSRF       string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]*Session
	ttl      time.Duration
	idle     time.Duration
	key      []byte
	now      func() time.Time
}

func newSessionStore(secret string, ttl, idle time.Duration) *sessionStore {
	return &sessionStore{
		sessions: make(map[string]*Session),
		ttl:      ttl,
		idle:     idle,
		key:      []byte(secret),
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (s *sessionStore) tokenHash(token string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *sessionStore) pruneLocked(now time.Time) {
	for id, sess := range s.sessions {
		if now.After(sess.ExpiresAt) || now.Sub(sess.LastSeenAt) > s.idle {
			delete(s.sessions, id)
		}
	}
}

func (s *sessionStore) create(user User) (*Session, string, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, "", err
	}
	csrf, err := randomToken(32)
	if err != nil {
		return nil, "", err
	}
	now := s.now()
	sess := &Session{
		ID:         s.tokenHash(token),
		User:       user,
		CSRF:       csrf,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(s.ttl),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	// Keep the token out of memory: only its SHA-256 hash is stored.
	s.sessions[sess.ID] = sess
	return sess, token, nil
}

func (s *sessionStore) get(token string) (*Session, bool) {
	if token == "" {
		return nil, false
	}
	id := s.tokenHash(token)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, false
	}
	if now.After(sess.ExpiresAt) || now.Sub(sess.LastSeenAt) > s.idle {
		delete(s.sessions, id)
		return nil, false
	}
	sess.LastSeenAt = now
	cp := *sess
	cp.User.Groups = append([]string(nil), sess.User.Groups...)
	return &cp, true
}

func (s *sessionStore) delete(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, s.tokenHash(token))
}

func csrfMatches(expected, provided string) bool {
	if expected == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

type oidcFlowState struct {
	Nonce     string
	Verifier  string
	ExpiresAt time.Time
}

type oidcStateStore struct {
	mu     sync.Mutex
	states map[string]oidcFlowState
	now    func() time.Time
}

func newOIDCStateStore() *oidcStateStore {
	return &oidcStateStore{
		states: make(map[string]oidcFlowState),
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func (s *oidcStateStore) create(nonce, verifier string) (string, error) {
	state, err := randomToken(32)
	if err != nil {
		return "", err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.states {
		if now.After(v.ExpiresAt) {
			delete(s.states, k)
		}
	}
	if len(s.states) >= 1000 {
		return "", errTooManyFlows
	}
	s.states[state] = oidcFlowState{Nonce: nonce, Verifier: verifier, ExpiresAt: now.Add(10 * time.Minute)}
	return state, nil
}

func (s *oidcStateStore) pop(state string) (oidcFlowState, bool) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.states[state]
	if !ok {
		return oidcFlowState{}, false
	}
	delete(s.states, state)
	if now.After(entry.ExpiresAt) {
		return oidcFlowState{}, false
	}
	return entry, true
}
