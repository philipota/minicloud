package credentials

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

const (
	sqlEnginePostgreSQL = "postgresql"
	sqlEngineMariaDB    = "mariadb"
)

var (
	// ErrInvalidCredential is returned when a credential application request
	// lacks a valid username or password.
	ErrInvalidCredential = errors.New("credentials: invalid credential")
	// ErrDatabaseAdminUnavailable is returned when no database administration
	// adapter can be resolved for a resource.
	ErrDatabaseAdminUnavailable = errors.New("credentials: database admin unavailable")
	// ErrLeaseNotActive is returned when attempting to rotate a lease that is no
	// longer active.
	ErrLeaseNotActive = errors.New("credentials: lease not active")

	credentialUsernameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)
)

// DatabaseAdmin is the SQL engine administration seam used by Applier.
// Implementations execute password changes and user revocation with an
// already-privileged connection. RevokeUser must be idempotent. Implementations
// must never include the password in returned errors or logs.
type DatabaseAdmin interface {
	ApplyPassword(ctx context.Context, username, password string) error
	RevokeUser(ctx context.Context, username string) error
}

// DatabaseAdminResolver returns the administration adapter for a database
// resource. It lets one Applier manage leases across multiple resources and
// engines.
type DatabaseAdminResolver func(ctx context.Context, resourceUID string) (DatabaseAdmin, error)

// Applier coordinates short-lived credential leases with the SQL engine:
// passwords are applied when issued, users are revoked before a lease is
// revoked, and rotation replaces both the database password and the lease.
// It never logs secrets and redacts them from returned errors.
type Applier struct {
	broker *Broker
	admins DatabaseAdminResolver
}

// NewApplier builds an Applier using the provided resolver. The resolver is
// called for each operation so callers can map resource UIDs to PostgreSQL or
// MariaDB administrative connections.
func NewApplier(broker *Broker, admins DatabaseAdminResolver) *Applier {
	return &Applier{broker: broker, admins: admins}
}

// NewApplierWithAdmin is a convenience constructor for an Applier bound to a
// single database administration adapter.
func NewApplierWithAdmin(broker *Broker, admin DatabaseAdmin) *Applier {
	return NewApplier(broker, func(context.Context, string) (DatabaseAdmin, error) {
		if admin == nil {
			return nil, ErrDatabaseAdminUnavailable
		}
		return admin, nil
	})
}

func (a *Applier) validate() error {
	if a == nil || a.broker == nil || a.broker.store == nil || a.broker.secrets == nil {
		return errors.New("credentials: applier not configured")
	}
	if a.admins == nil {
		return errors.New("credentials: database admin resolver not configured")
	}
	return nil
}

func (a *Applier) adminFor(ctx context.Context, resourceUID string) (DatabaseAdmin, error) {
	admin, err := a.admins(ctx, resourceUID)
	if err != nil {
		return nil, fmt.Errorf("credentials: resolve database admin: %w", err)
	}
	if admin == nil {
		return nil, ErrDatabaseAdminUnavailable
	}
	return admin, nil
}

// Apply applies the supplied plaintext password to the lease's database user.
// The password is never included in returned errors.
func (a *Applier) Apply(ctx context.Context, lease domain.CredentialLease, password string) error {
	if err := a.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(lease.ResourceUID) == "" || validateCredentialUsername(lease.Username) != nil {
		return ErrInvalidCredential
	}
	if password == "" {
		return ErrInvalidCredential
	}
	admin, err := a.adminFor(ctx, lease.ResourceUID)
	if err != nil {
		return err
	}
	if err := admin.ApplyPassword(ctx, lease.Username, password); err != nil {
		return sanitizeSecretError(err, password, "credentials: apply database password for %q", lease.Username)
	}
	return nil
}

// Issue creates a lease through the broker and applies its password to the
// database. If applying or persisting the credential fails, the lease, secret
// and database user are rolled back on a best-effort basis.
func (a *Applier) Issue(ctx context.Context, tenantUID, resourceUID, username string, ttl time.Duration) (IssuedCredential, error) {
	if err := a.validate(); err != nil {
		return IssuedCredential{}, err
	}
	admin, err := a.adminFor(ctx, resourceUID)
	if err != nil {
		return IssuedCredential{}, err
	}
	return a.issueWithAdmin(ctx, admin, tenantUID, resourceUID, username, ttl)
}

func (a *Applier) issueWithAdmin(ctx context.Context, admin DatabaseAdmin, tenantUID, resourceUID, username string, ttl time.Duration) (IssuedCredential, error) {
	issued, err := a.broker.Issue(ctx, tenantUID, resourceUID, username, ttl)
	if err != nil {
		return IssuedCredential{}, err
	}
	if err := admin.ApplyPassword(ctx, issued.Lease.Username, issued.Password); err != nil {
		errs := []error{
			sanitizeSecretError(err, issued.Password, "credentials: apply database password for %q", issued.Lease.Username),
		}
		if rollbackErr := admin.RevokeUser(ctx, issued.Lease.Username); rollbackErr != nil {
			errs = append(errs, sanitizeSecretError(rollbackErr, issued.Password, "credentials: rollback database user %q", issued.Lease.Username))
		}
		if rollbackErr := a.broker.Revoke(ctx, issued.Lease.UID); rollbackErr != nil {
			errs = append(errs, sanitizeSecretError(rollbackErr, issued.Password, "credentials: rollback credential lease"))
		}
		return IssuedCredential{}, errors.Join(errs...)
	}
	return issued, nil
}

// Revoke removes the database user before revoking the lease and deleting its
// encrypted secret. It is idempotent and safe to retry after a partial failure.
func (a *Applier) Revoke(ctx context.Context, leaseUID string) error {
	if err := a.validate(); err != nil {
		return err
	}
	lease, err := a.broker.store.GetCredentialLease(ctx, leaseUID)
	if err != nil {
		return err
	}
	admin, err := a.adminFor(ctx, lease.ResourceUID)
	if err != nil {
		return err
	}
	if err := admin.RevokeUser(ctx, lease.Username); err != nil {
		return fmt.Errorf("credentials: revoke database user %q: %w", lease.Username, err)
	}
	return a.broker.Revoke(ctx, leaseUID)
}

// Rotate revokes the current database user and lease, then issues and applies
// a new password for the same tenant, resource and username. If issuing or
// applying the replacement fails, the old credential is already unusable and
// the failed replacement is rolled back.
func (a *Applier) Rotate(ctx context.Context, leaseUID string, ttl time.Duration) (IssuedCredential, error) {
	if err := a.validate(); err != nil {
		return IssuedCredential{}, err
	}
	old, err := a.broker.store.GetCredentialLease(ctx, leaseUID)
	if err != nil {
		return IssuedCredential{}, err
	}
	if old.Status != domain.CredentialLeaseStatusActive {
		return IssuedCredential{}, ErrLeaseNotActive
	}
	admin, err := a.adminFor(ctx, old.ResourceUID)
	if err != nil {
		return IssuedCredential{}, err
	}
	if err := admin.RevokeUser(ctx, old.Username); err != nil {
		return IssuedCredential{}, fmt.Errorf("credentials: revoke database user %q: %w", old.Username, err)
	}
	if err := a.broker.Revoke(ctx, old.UID); err != nil {
		return IssuedCredential{}, err
	}
	return a.issueWithAdmin(ctx, admin, old.TenantUID, old.ResourceUID, old.Username, ttl)
}

// CleanupExpired revokes database users for expired leases and then delegates
// lease/secret cleanup to the broker. It is idempotent and safe to run in a
// periodic controller hook.
func (a *Applier) CleanupExpired(ctx context.Context, now time.Time) (int, error) {
	return a.cleanupExpiredForTenant(ctx, "", now)
}

func (a *Applier) CleanupExpiredForTenant(ctx context.Context, tenantUID string, now time.Time) (int, error) {
	return a.cleanupExpiredForTenant(ctx, tenantUID, now)
}

func (a *Applier) cleanupExpiredForTenant(ctx context.Context, tenantUID string, now time.Time) (int, error) {
	if err := a.validate(); err != nil {
		return 0, err
	}
	if now.IsZero() {
		now = a.broker.clock()
	}
	expired, err := a.broker.store.ListExpiredCredentialLeases(ctx, now)
	if err != nil {
		return 0, err
	}
	for _, lease := range expired {
		if tenantUID != "" && lease.TenantUID != tenantUID {
			continue
		}
		admin, err := a.adminFor(ctx, lease.ResourceUID)
		if err != nil {
			return 0, err
		}
		if err := admin.RevokeUser(ctx, lease.Username); err != nil {
			return 0, fmt.Errorf("credentials: revoke expired database user %q: %w", lease.Username, err)
		}
	}
	return a.broker.cleanupExpiredForTenant(ctx, tenantUID, now)
}

// SQLExecutor is the minimal execution seam used by SQLDatabaseAdmin. It is
// satisfied by *sql.DB, *sql.Conn and *sql.Tx.
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// SQLDatabaseAdmin applies and revokes users directly on PostgreSQL or MariaDB
// using SQL DDL. Passwords are non-empty and identifiers are validated before
// any statement is built.
type SQLDatabaseAdmin struct {
	engine string
	exec   SQLExecutor
}

// NewSQLDatabaseAdmin builds a SQLDatabaseAdmin for "postgresql" (or
// "postgres") and "mariadb".
func NewSQLDatabaseAdmin(engine string, exec SQLExecutor) (*SQLDatabaseAdmin, error) {
	normalized, ok := normalizeSQLEngine(engine)
	if !ok {
		return nil, fmt.Errorf("credentials: unsupported SQL engine %q", engine)
	}
	if exec == nil {
		return nil, errors.New("credentials: SQL executor not configured")
	}
	return &SQLDatabaseAdmin{engine: normalized, exec: exec}, nil
}

func normalizeSQLEngine(engine string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "postgresql", "pg":
		return sqlEnginePostgreSQL, true
	case "mariadb":
		return sqlEngineMariaDB, true
	default:
		return "", false
	}
}

func validateCredentialUsername(username string) error {
	if !credentialUsernameRE.MatchString(username) {
		return fmt.Errorf("%w: invalid SQL username", ErrInvalidCredential)
	}
	return nil
}

func quoteSQLIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteSQLString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func quoteMariaDBString(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// ApplyPassword creates or updates the database user with the supplied
// password. On PostgreSQL an ALTER ROLE is attempted first and CREATE ROLE is
// used when the role does not exist; on MariaDB the account is created if
// needed and then updated.
func (a *SQLDatabaseAdmin) ApplyPassword(ctx context.Context, username, password string) error {
	if a == nil || a.exec == nil {
		return errors.New("credentials: SQL database admin not configured")
	}
	if err := validateCredentialUsername(username); err != nil {
		return err
	}
	if password == "" || strings.ContainsRune(password, '\x00') {
		return ErrInvalidCredential
	}
	switch a.engine {
	case sqlEnginePostgreSQL:
		alter := "ALTER ROLE " + quoteSQLIdent(username) + " WITH LOGIN PASSWORD " + quoteSQLString(password)
		if _, err := a.exec.ExecContext(ctx, alter); err == nil {
			return nil
		} else if !isUndefinedRoleError(err) {
			return sanitizeSecretError(err, password, "credentials: apply PostgreSQL password for %q", username)
		}
		create := "CREATE ROLE " + quoteSQLIdent(username) + " WITH LOGIN PASSWORD " + quoteSQLString(password)
		if _, err := a.exec.ExecContext(ctx, create); err != nil {
			return sanitizeSecretError(err, password, "credentials: create PostgreSQL role %q", username)
		}
		return nil
	case sqlEngineMariaDB:
		account := quoteMariaDBString(username) + "@'%'"
		create := "CREATE USER IF NOT EXISTS " + account + " IDENTIFIED BY " + quoteMariaDBString(password)
		if _, err := a.exec.ExecContext(ctx, create); err != nil {
			return sanitizeSecretError(err, password, "credentials: create MariaDB user %q", username)
		}
		alter := "ALTER USER " + account + " IDENTIFIED BY " + quoteMariaDBString(password)
		if _, err := a.exec.ExecContext(ctx, alter); err != nil {
			return sanitizeSecretError(err, password, "credentials: apply MariaDB password for %q", username)
		}
		return nil
	default:
		return fmt.Errorf("credentials: unsupported SQL engine %q", a.engine)
	}
}

// RevokeUser drops the database user if it exists.
func (a *SQLDatabaseAdmin) RevokeUser(ctx context.Context, username string) error {
	if a == nil || a.exec == nil {
		return errors.New("credentials: SQL database admin not configured")
	}
	if err := validateCredentialUsername(username); err != nil {
		return err
	}
	var stmt string
	switch a.engine {
	case sqlEnginePostgreSQL:
		stmt = "DROP ROLE IF EXISTS " + quoteSQLIdent(username)
	case sqlEngineMariaDB:
		stmt = "DROP USER IF EXISTS " + quoteMariaDBString(username) + "@'%'"
	default:
		return fmt.Errorf("credentials: unsupported SQL engine %q", a.engine)
	}
	if _, err := a.exec.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("credentials: revoke SQL user %q: %w", username, err)
	}
	return nil
}

func isUndefinedRoleError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "doesn't exist") ||
		strings.Contains(msg, "n'existe pas")
}

// redactedError preserves error wrapping while keeping its rendered message
// free of secret values.
type redactedError struct {
	message string
	cause   error
}

func (e *redactedError) Error() string { return e.message }
func (e *redactedError) Unwrap() error { return e.cause }

func sanitizeSecretError(err error, secret, format string, args ...any) error {
	if err == nil {
		return nil
	}
	detail := err.Error()
	if secret != "" {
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
	message := fmt.Sprintf(format, args...)
	if detail != "" {
		message += ": " + detail
	}
	return &redactedError{message: message, cause: err}
}
