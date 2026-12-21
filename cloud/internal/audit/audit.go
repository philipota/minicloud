package audit

import (
	"context"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type Logger struct{ store *store.Store }

func NewLogger(st *store.Store) *Logger { return &Logger{store: st} }

func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range t {
			kl := strings.ToLower(k)
			if strings.Contains(kl, "secret") || strings.Contains(kl, "password") || strings.Contains(kl, "token") || strings.Contains(kl, "private_key") || strings.Contains(kl, "credential") {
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
		uid, err := domain.NewUID("aud")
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
