package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
)

// CredentialAdminProvider is an optional provider capability used by the
// credentials API to apply short-lived database passwords directly on the
// SQL engine. Implementations must never include passwords in errors.
type CredentialAdminProvider interface {
	CredentialDatabaseAdmin(ctx context.Context, resource domain.Resource) (credentials.DatabaseAdmin, error)
}

var _ CredentialAdminProvider = (*sqlProvider)(nil)

// CredentialDatabaseAdmin resolves the administrative SQL connection for a
// PostgreSQL or MariaDB resource and returns a credentials.DatabaseAdmin
// adapter. The connection is opened per operation and closed afterwards.
func (p *sqlProvider) CredentialDatabaseAdmin(ctx context.Context, r domain.Resource) (credentials.DatabaseAdmin, error) {
	if p == nil || p.simpleProvider == nil || p.sec == nil {
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	engine := strings.ToLower(strings.TrimSpace(p.typ.Kind))
	if engine == "" {
		engine = strings.ToLower(strings.TrimSpace(r.Type))
	}
	switch engine {
	case "postgresql", "postgres", "mariadb", "mysql":
	default:
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	adminRef := strings.TrimSpace(r.SecretRefs["password"])
	if adminRef == "" {
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	adminPass, err := p.sec.Reveal(ctx, r.TenantUID, adminRef)
	if err != nil {
		return nil, fmt.Errorf("credentials: database admin secret unavailable: %w", err)
	}
	host, _ := r.Outputs["host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := sqlPort(r.Outputs["port"])
	if port <= 0 {
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	adminUser, _ := r.Outputs["username"].(string)
	adminUser = strings.TrimSpace(adminUser)
	if adminUser == "" {
		if engine == "mysql" || engine == "mariadb" {
			adminUser = "root"
		} else {
			adminUser = "app"
		}
	}
	factory := p.adminFactory
	if factory == nil {
		root := p.postgresRootCert
		factory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
			return openSQLAdminWithRoot(ctx, engine, addr, user, password, root)
		}
	}
	return &sqlCredentialAdmin{
		factory:         factory,
		engine:          engine,
		addr:            net.JoinHostPort(host, strconv.Itoa(port)),
		user:            adminUser,
		adminCredential: string(adminPass),
	}, nil
}

type sqlCredentialAdmin struct {
	factory         sqlAdminFactory
	engine          string
	addr            string
	user            string
	adminCredential string
}

func (a *sqlCredentialAdmin) withAdmin(ctx context.Context, fn func(sqlAdmin) error) error {
	if a == nil || a.factory == nil {
		return credentials.ErrDatabaseAdminUnavailable
	}
	admin, err := a.factory(ctx, a.engine, a.addr, a.user, a.adminCredential)
	if err != nil {
		return redactSQLCredentialError(err, "credentials: open database admin connection", a.adminCredential)
	}
	if admin == nil {
		return credentials.ErrDatabaseAdminUnavailable
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	return fn(admin)
}

// ApplyPassword creates or updates the SQL user with the supplied password.
func (a *sqlCredentialAdmin) ApplyPassword(ctx context.Context, username, password string) error {
	if strings.TrimSpace(username) == "" || password == "" || strings.ContainsRune(password, '\x00') {
		return credentials.ErrInvalidCredential
	}
	return a.withAdmin(ctx, func(admin sqlAdmin) error {
		if err := admin.EnsureUser(ctx, sqlUserDecl{Name: username}, password); err != nil {
			return redactSQLCredentialError(err, fmt.Sprintf("credentials: apply database password for %q", username), password, a.adminCredential)
		}
		return nil
	})
}

// RevokeUser drops the SQL user if it exists. It is idempotent.
func (a *sqlCredentialAdmin) RevokeUser(ctx context.Context, username string) error {
	if strings.TrimSpace(username) == "" {
		return credentials.ErrInvalidCredential
	}
	return a.withAdmin(ctx, func(admin sqlAdmin) error {
		if err := admin.DeleteUser(ctx, username); err != nil {
			return redactSQLCredentialError(err, fmt.Sprintf("credentials: revoke database user %q", username), a.adminCredential)
		}
		return nil
	})
}

func redactSQLCredentialError(err error, prefix string, secrets ...string) error {
	if err == nil {
		return nil
	}
	detail := err.Error()
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		variants := []string{
			secret,
			strings.ReplaceAll(secret, "'", "''"),
			strings.ReplaceAll(strings.ReplaceAll(secret, `\`, `\\`), "'", "''"),
		}
		for _, variant := range variants {
			if variant != "" {
				detail = strings.ReplaceAll(detail, variant, "[redacted]")
			}
		}
	}
	if detail != "" {
		detail = ": " + detail
	}
	return errors.New(prefix + detail)
}
