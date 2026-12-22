package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/store"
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
	st       *store.Store
}

func NewSessionStore(ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &SessionStore{sessions: map[string]*WebSession{}, ttl: ttl}
}

// NewSessionStoreWithStore persiste les sessions dans la base du control
// plane afin que plusieurs instances cloudd les partagent.
func NewSessionStoreWithStore(st *store.Store, ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &SessionStore{sessions: map[string]*WebSession{}, ttl: ttl, st: st}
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
	if s.st != nil {
		payload, err := json.Marshal(p)
		if err != nil {
			return "", nil, err
		}
		ctx := context.Background()
		_ = s.st.PruneWebSessions(ctx, now)
		if err := s.st.CreateWebSession(ctx, sessionHash(raw), store.WebSessionRecord{
			PrincipalPayload: payload, CSRFToken: csrf, SecurityStamp: p.SecurityStamp,
			ExpiresAt: sess.ExpiresAt, LastSeen: now, CreatedAt: now,
		}); err != nil {
			return "", nil, err
		}
		cp := *sess
		return raw, &cp, nil
	}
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
	if s.st != nil {
		rec, err := s.st.GetWebSession(context.Background(), sessionHash(raw))
		if err != nil {
			return nil, false
		}
		var p Principal
		if err := json.Unmarshal(rec.PrincipalPayload, &p); err != nil {
			return nil, false
		}
		now := time.Now().UTC()
		sess := &WebSession{Principal: p, SecurityStamp: rec.SecurityStamp, CSRFToken: rec.CSRFToken, ExpiresAt: rec.ExpiresAt, LastSeen: now}
		return sess, true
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
	if s.st != nil {
		_ = s.st.DeleteWebSession(context.Background(), sessionHash(raw))
		return
	}
	s.mu.Lock()
	delete(s.sessions, sessionHash(raw))
	s.mu.Unlock()
}
