package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

type WebSession struct {
	Principal     Principal
	SecurityStamp string
	CSRFToken     string
	ExpiresAt     time.Time
	LastSeen      time.Time
}

type SessionStore struct {
	mu       sync.Mutex
	sessions map[string]*WebSession
	ttl      time.Duration
}

func NewSessionStore(ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &SessionStore{sessions: map[string]*WebSession{}, ttl: ttl}
}

func sessionHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomB64(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (s *SessionStore) Create(p Principal) (string, *WebSession, error) {
	raw, err := randomB64(32)
	if err != nil {
		return "", nil, err
	}
	csrf, err := randomB64(32)
	if err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	sess := &WebSession{Principal: p, SecurityStamp: p.SecurityStamp, CSRFToken: csrf, ExpiresAt: now.Add(s.ttl), LastSeen: now}
	s.mu.Lock()
	for k, v := range s.sessions {
		if now.After(v.ExpiresAt) || now.Sub(v.LastSeen) > 2*time.Hour {
			delete(s.sessions, k)
		}
	}
	s.sessions[sessionHash(raw)] = sess
	s.mu.Unlock()
	cp := *sess
	return raw, &cp, nil
}

func (s *SessionStore) Get(raw string) (*WebSession, bool) {
	if raw == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionHash(raw)]
	if !ok {
		return nil, false
	}
	now := time.Now().UTC()
	if now.After(sess.ExpiresAt) {
		delete(s.sessions, sessionHash(raw))
		return nil, false
	}
	sess.LastSeen = now
	cp := *sess
	return &cp, true
}

func (s *SessionStore) Delete(raw string) {
	if raw == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, sessionHash(raw))
	s.mu.Unlock()
}
