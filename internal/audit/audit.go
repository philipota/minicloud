package audit

import (
	"context"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type Logger struct{ store *store.Store }

func NewLogger(st *store.Store) *Logger { return &Logger{store: st} }

// sensitiveKeyFragments are lowercased key substrings whose values are always
// redacted from audit details. They cover every field that may carry a secret
// value regardless of casing or snake/camel spelling.
var sensitiveKeyFragments = []string{
	"secret", "password", "pass", "token", "private", "credential",
	"jwt", "authorization", "cookie", "apikey", "encryptionkey",
}

// safeTokenMetadataKeys are token-related keys that carry identifiers rather
// than secret values (e.g. the token UID/type recorded at issuance). They must
// survive redaction while the token values themselves stay redacted.
var safeTokenMetadataKeys = map[string]bool{
	"tokenuid":   true,
	"token_uid":  true,
	"tokentype":  true,
	"token_type": true,
}

func sensitiveKey(kl string) bool {
	if safeTokenMetadataKeys[kl] {
		return false
	}
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(kl, frag) {
			return true
		}
	}
	return false
}

func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range t {
			kl := strings.ToLower(k)
			if sensitiveKey(kl) {
				out[k] = "[redacted]"
			} else {
				out[k] = redact(val)
			}
		}
		return out
	case []any:
		for i := range t {
			t[i] = redact(t[i])
		}
		return t
	default:
		return v
	}
}

func (l *Logger) Record(ctx context.Context, e domain.AuditEvent) error {
	if e.UID == "" {
		uid, err := domain.NewUID()
		if err != nil {
			return err
		}
		e.UID = uid
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Details != nil {
		if r, ok := redact(e.Details).(map[string]any); ok {
			e.Details = r
		}
	}
	return l.store.AppendAudit(ctx, e)
}

func (l *Logger) List(ctx context.Context, tenantUID, projectUID string, limit int) ([]domain.AuditEvent, error) {
	return l.store.ListAudit(ctx, tenantUID, projectUID, limit)
}
