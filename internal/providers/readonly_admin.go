package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
)

// ReadOnlyDatabaseAdmin provisions and revokes dedicated read-only SQL users.
// Implementations must never include passwords or admin secrets in errors.
type ReadOnlyDatabaseAdmin interface {
	EnsureReadOnlyUser(ctx context.Context, resource domain.Resource, username, password string, databases []string) error
	RevokeReadOnlyUser(ctx context.Context, resource domain.Resource, username string) error
}

var _ ReadOnlyDatabaseAdmin = (*sqlProvider)(nil)

// readonlySQLAdmin is the optional admin-level capability implemented by the
// concrete PostgreSQL and MySQL/MariaDB admin connections. Keeping it separate
// from sqlAdmin avoids requiring existing admin fakes to implement read-only
// provisioning methods.
type readonlySQLAdmin interface {
	EnsureReadOnlyUser(ctx context.Context, username, password string, databases []string) error
	RevokeReadOnlyUser(ctx context.Context, username string) error
}

var (
	_ readonlySQLAdmin = (*postgresAdmin)(nil)
	_ readonlySQLAdmin = (*mysqlAdmin)(nil)
)

type readOnlySQLConfig struct {
	factory         sqlAdminFactory
	engine          string
	addr            string
	user            string
	adminCredential string
}

func normalizeReadOnlySQLEngine(kind string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(kind))
	if idx := strings.IndexByte(value, '/'); idx >= 0 {
		prefix := value[:idx]
		if prefix != "sql" && prefix != "db" {
			return "", false
		}
		value = value[idx+1:]
	}
	switch value {
	case "postgresql", "postgres":
		return "postgresql", true
	case "mariadb":
		return "mariadb", true
	case "mysql":
		return "mysql", true
	default:
		return "", false
	}
}

func isPostgresReadOnlyEngine(engine string) bool {
	return engine == "postgresql"
}

func validateReadOnlyAdminHost(host string) error {
	if host == "" {
		return errors.New("invalid SQL host")
	}
	candidate := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if net.ParseIP(candidate) != nil {
		return nil
	}
	if len(host) > 253 || strings.Contains(host, "..") {
		return errors.New("invalid SQL host")
	}
	for i, r := range host {
		alnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !alnum && r != '.' && r != '-' && r != '_' {
			return errors.New("invalid SQL host")
		}
		if (i == 0 || i == len(host)-1) && !alnum {
			return errors.New("invalid SQL host")
		}
	}
	return nil
}

func validateReadOnlyAdminUser(user string) error {
	if !sqlIdentRE.MatchString(user) {
		return errors.New("invalid SQL admin username")
	}
	return nil
}

func validateReadOnlyUsername(engine, username string) error {
	if !sqlIdentRE.MatchString(username) {
		return fmt.Errorf("%w: invalid SQL username", credentials.ErrInvalidCredential)
	}
	if !isPostgresReadOnlyEngine(engine) && len(username) > 32 {
		return fmt.Errorf("%w: SQL username exceeds 32 characters", credentials.ErrInvalidCredential)
	}
	return nil
}

func validateReadOnlyUserArgs(engine, username, password string, databases []string) ([]string, error) {
	if err := validateReadOnlyUsername(engine, username); err != nil {
		return nil, err
	}
	if password == "" || strings.ContainsRune(password, '\x00') {
		return nil, credentials.ErrInvalidCredential
	}
	if len(databases) == 0 {
		return nil, fmt.Errorf("%w: at least one database is required", credentials.ErrInvalidCredential)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(databases))
	for _, database := range databases {
		if err := validateSQLIdentifier("nom de base", database); err != nil {
			return nil, fmt.Errorf("%w: %v", credentials.ErrInvalidCredential, err)
		}
		if seen[database] {
			continue
		}
		seen[database] = true
		out = append(out, database)
	}
	return out, nil
}

func (p *sqlProvider) resolveReadOnlySQLConfig(ctx context.Context, r domain.Resource) (readOnlySQLConfig, error) {
	if p == nil || p.simpleProvider == nil || p.sec == nil {
		return readOnlySQLConfig{}, credentials.ErrDatabaseAdminUnavailable
	}
	if r.Provider != "" {
		switch strings.ToLower(strings.TrimSpace(r.Provider)) {
		case "sql", "db":
		default:
			return readOnlySQLConfig{}, fmt.Errorf("%w: unsupported SQL provider %q", credentials.ErrDatabaseAdminUnavailable, r.Provider)
		}
	}
	providerKind := strings.TrimSpace(p.typ.Kind)
	resourceType := strings.TrimSpace(r.Type)
	engineKind := providerKind
	if engineKind == "" {
		engineKind = resourceType
	}
	engine, ok := normalizeReadOnlySQLEngine(engineKind)
	if !ok {
		return readOnlySQLConfig{}, fmt.Errorf("%w: unsupported SQL engine %q", credentials.ErrDatabaseAdminUnavailable, engineKind)
	}
	if resourceType != "" {
		resourceEngine, resourceOK := normalizeReadOnlySQLEngine(resourceType)
		if !resourceOK {
			return readOnlySQLConfig{}, fmt.Errorf("%w: unsupported SQL resource type %q", credentials.ErrDatabaseAdminUnavailable, resourceType)
		}
		if isPostgresReadOnlyEngine(engine) != isPostgresReadOnlyEngine(resourceEngine) {
			return readOnlySQLConfig{}, fmt.Errorf("%w: SQL resource type %q does not match provider %q", credentials.ErrDatabaseAdminUnavailable, resourceType, providerKind)
		}
	}
	adminRef := strings.TrimSpace(r.SecretRefs["password"])
	if adminRef == "" {
		return readOnlySQLConfig{}, fmt.Errorf("%w: admin password secretRef missing", credentials.ErrDatabaseAdminUnavailable)
	}
	adminPass, err := p.sec.Reveal(ctx, r.TenantUID, adminRef)
	if err != nil {
		return readOnlySQLConfig{}, fmt.Errorf("%w: database admin secret unavailable: %w", credentials.ErrDatabaseAdminUnavailable, err)
	}
	host, _ := r.Outputs["host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	if err := validateReadOnlyAdminHost(host); err != nil {
		return readOnlySQLConfig{}, fmt.Errorf("%w: %v", credentials.ErrDatabaseAdminUnavailable, err)
	}
	port := sqlPort(r.Outputs["port"])
	if port <= 0 || port > 65535 {
		return readOnlySQLConfig{}, fmt.Errorf("%w: invalid SQL port", credentials.ErrDatabaseAdminUnavailable)
	}
	adminUser, _ := r.Outputs["adminUsername"].(string)
	adminUser = strings.TrimSpace(adminUser)
	if adminUser == "" {
		adminUser, _ = r.Outputs["username"].(string)
		adminUser = strings.TrimSpace(adminUser)
	}
	if adminUser == "" {
		if isPostgresReadOnlyEngine(engine) {
			adminUser = "app"
		} else {
			adminUser = "root"
		}
	}
	if err := validateReadOnlyAdminUser(adminUser); err != nil {
		return readOnlySQLConfig{}, fmt.Errorf("%w: %v", credentials.ErrDatabaseAdminUnavailable, err)
	}
	factory := p.adminFactory
	if factory == nil {
		root := p.postgresRootCert
		factory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
			return openSQLAdminWithRoot(ctx, engine, addr, user, password, root)
		}
	}
	return readOnlySQLConfig{
		factory:         factory,
		engine:          engine,
		addr:            net.JoinHostPort(host, strconv.Itoa(port)),
		user:            adminUser,
		adminCredential: string(adminPass),
	}, nil
}

func (p *sqlProvider) ReadOnlyDatabaseAdmin(ctx context.Context, r domain.Resource) (ReadOnlyDatabaseAdmin, error) {
	if _, err := p.resolveReadOnlySQLConfig(ctx, r); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *sqlProvider) EnsureReadOnlyUser(ctx context.Context, r domain.Resource, username, password string, databases []string) error {
	cfg, err := p.resolveReadOnlySQLConfig(ctx, r)
	if err != nil {
		return err
	}
	return cfg.ensure(ctx, username, password, databases)
}

func (p *sqlProvider) RevokeReadOnlyUser(ctx context.Context, r domain.Resource, username string) error {
	cfg, err := p.resolveReadOnlySQLConfig(ctx, r)
	if err != nil {
		return err
	}
	return cfg.revoke(ctx, username)
}

func (c readOnlySQLConfig) withAdmin(ctx context.Context, fn func(readonlySQLAdmin) error) error {
	if c.factory == nil {
		return credentials.ErrDatabaseAdminUnavailable
	}
	admin, err := c.factory(ctx, c.engine, c.addr, c.user, c.adminCredential)
	if err != nil {
		return redactSQLCredentialError(err, "readonly: open database admin connection", c.adminCredential)
	}
	if admin == nil {
		return credentials.ErrDatabaseAdminUnavailable
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	readonly, ok := admin.(readonlySQLAdmin)
	if !ok {
		return fmt.Errorf("%w: read-only database admin not supported for %s", credentials.ErrDatabaseAdminUnavailable, c.engine)
	}
	return fn(readonly)
}

func (c readOnlySQLConfig) ensure(ctx context.Context, username, password string, databases []string) error {
	dbs, err := validateReadOnlyUserArgs(c.engine, username, password, databases)
	if err != nil {
		return err
	}
	return c.withAdmin(ctx, func(admin readonlySQLAdmin) error {
		if err := admin.EnsureReadOnlyUser(ctx, username, password, dbs); err != nil {
			return redactSQLCredentialError(err, fmt.Sprintf("readonly: ensure database user %q", username), password, c.adminCredential)
		}
		return nil
	})
}

func (c readOnlySQLConfig) revoke(ctx context.Context, username string) error {
	if err := validateReadOnlyUsername(c.engine, username); err != nil {
		return err
	}
	return c.withAdmin(ctx, func(admin readonlySQLAdmin) error {
		if err := admin.RevokeReadOnlyUser(ctx, username); err != nil {
			return redactSQLCredentialError(err, fmt.Sprintf("readonly: revoke database user %q", username), c.adminCredential)
		}
		return nil
	})
}

func applyPostgresReadOnlyGrants(ctx context.Context, conn *pgx.Conn, role string) error {
	statements := []string{
		"REVOKE ALL PRIVILEGES ON SCHEMA public FROM " + role,
		"REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM " + role,
		"REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM " + role,
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM " + role,
		"GRANT USAGE ON SCHEMA public TO " + role,
		"GRANT SELECT ON ALL TABLES IN SCHEMA public TO " + role,
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO " + role,
	}
	for _, stmt := range statements {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (a *postgresAdmin) EnsureReadOnlyUser(ctx context.Context, username, password string, databases []string) error {
	if a == nil || a.conn == nil {
		return errors.New("connexion PostgreSQL indisponible")
	}
	dbs, err := validateReadOnlyUserArgs("postgresql", username, password, databases)
	if err != nil {
		return err
	}
	role := quotePGIdent(username)
	var exists bool
	if err := a.conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)", username).Scan(&exists); err != nil {
		return err
	}
	var roleStmt string
	if exists {
		roleStmt = "ALTER ROLE " + role + " WITH LOGIN PASSWORD " + quoteSQLLiteral(password)
	} else {
		roleStmt = "CREATE ROLE " + role + " WITH LOGIN PASSWORD " + quoteSQLLiteral(password)
	}
	if _, err := a.conn.Exec(ctx, roleStmt); err != nil {
		return err
	}
	if _, err := a.conn.Exec(ctx, "ALTER ROLE "+role+" SET default_transaction_read_only = on"); err != nil {
		return err
	}
	for _, database := range dbs {
		dbIdent := quotePGIdent(database)
		if _, err := a.conn.Exec(ctx, "REVOKE ALL PRIVILEGES ON DATABASE "+dbIdent+" FROM "+role); err != nil {
			return err
		}
		if _, err := a.conn.Exec(ctx, "GRANT CONNECT ON DATABASE "+dbIdent+" TO "+role); err != nil {
			return err
		}
		target, err := a.connectDatabase(ctx, database)
		if err != nil {
			return err
		}
		if err := applyPostgresReadOnlyGrants(ctx, target, role); err != nil {
			_ = target.Close(context.Background())
			return err
		}
		if err := target.Close(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (a *postgresAdmin) RevokeReadOnlyUser(ctx context.Context, username string) error {
	if a == nil || a.conn == nil {
		return errors.New("connexion PostgreSQL indisponible")
	}
	if err := validateReadOnlyUsername("postgresql", username); err != nil {
		return err
	}
	role := quotePGIdent(username)
	// Privileges and default ACL entries live in each database where the role
	// was granted access. DROP OWNED is best effort cleanup before DROP ROLE.
	if rows, err := a.conn.Query(ctx, "SELECT datname FROM pg_database WHERE datallowconn AND NOT datistemplate"); err == nil {
		var databases []string
		for rows.Next() {
			var name string
			if serr := rows.Scan(&name); serr == nil {
				databases = append(databases, name)
			}
		}
		rows.Close()
		for _, database := range databases {
			target, cerr := a.connectDatabase(ctx, database)
			if cerr != nil {
				continue
			}
			_, _ = target.Exec(ctx, "DROP OWNED BY "+role)
			_ = target.Close(context.Background())
		}
	}
	_, err := a.conn.Exec(ctx, "DROP ROLE IF EXISTS "+role)
	return err
}

func (a *mysqlAdmin) EnsureReadOnlyUser(ctx context.Context, username, password string, databases []string) error {
	if a == nil || a.db == nil {
		return errors.New("connexion MariaDB indisponible")
	}
	dbs, err := validateReadOnlyUserArgs("mysql", username, password, databases)
	if err != nil {
		return err
	}
	account := quoteMySQLLiteral(username) + "@'%'"
	if _, err := a.db.ExecContext(ctx, "CREATE USER IF NOT EXISTS "+account+" IDENTIFIED BY "+quoteMySQLLiteral(password)); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, "ALTER USER "+account+" IDENTIFIED BY "+quoteMySQLLiteral(password)); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, "REVOKE ALL PRIVILEGES, GRANT OPTION FROM "+account); err != nil {
		return err
	}
	for _, database := range dbs {
		stmt := "GRANT SELECT, SHOW VIEW ON " + quoteMySQLIdent(database) + ".* TO " + account
		if _, err := a.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (a *mysqlAdmin) RevokeReadOnlyUser(ctx context.Context, username string) error {
	if a == nil || a.db == nil {
		return errors.New("connexion MariaDB indisponible")
	}
	if err := validateReadOnlyUsername("mysql", username); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, "DROP USER IF EXISTS "+quoteMySQLLiteral(username)+"@'%'")
	return err
}
