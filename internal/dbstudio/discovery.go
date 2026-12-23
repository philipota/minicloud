package dbstudio

import (
	"context"
	"strings"

	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// ResolveGovernanceDSN returns the governance PostgreSQL DSN. An explicit
// server environment DSN takes precedence; otherwise MiniCloud discovers a
// deployed dbstudio/studio resource and reveals its private secretRef.
func ResolveGovernanceDSN(ctx context.Context, st *store.Store, sec *secrets.Service, tenantUID string) string {
	if dsn := strings.TrimSpace(GovernanceDSN()); dsn != "" {
		return dsn
	}
	if st == nil || sec == nil || strings.TrimSpace(tenantUID) == "" {
		return ""
	}
	items, err := st.ListResources(ctx, tenantUID, "", "")
	if err != nil {
		return ""
	}
	for _, item := range items {
		if item.Provider != "dbstudio" || item.Type != "studio" || item.TenantUID != tenantUID {
			continue
		}
		ref := strings.TrimSpace(item.SecretRefs["governanceDsn"])
		if ref == "" {
			continue
		}
		if raw, rerr := sec.Reveal(ctx, tenantUID, ref); rerr == nil {
			if dsn := strings.TrimSpace(string(raw)); dsn != "" {
				return dsn
			}
		}
	}
	return ""
}
