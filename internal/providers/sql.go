package providers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

var (
	sqlIdentRE     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)
	sqlPrivilegeRE = regexp.MustCompile(`^[A-Za-z]+(?: [A-Za-z]+)*$`)
)

type sqlDatabaseDecl struct {
	Name      string `json:"name"`
	Owner     string `json:"owner,omitempty"`
	Encoding  string `json:"encoding,omitempty"`
	Collation string `json:"collation,omitempty"`
	Charset   string `json:"charset,omitempty"`
}

type sqlUserDecl struct {
	Name           string          `json:"name"`
	Databases      []string        `json:"databases,omitempty"`
	Privileges     json.RawMessage `json:"privileges,omitempty"`
	PasswordSecret string          `json:"passwordSecret,omitempty"`
	// CredentialMode is the optional credential policy: "static" (default) keeps
	// a long-lived generated password in a secret ref; "lease" issues a
	// short-lived credential through the credentials broker (max 24h).
	CredentialMode string `json:"credentialMode,omitempty"`
}

type sqlSpec struct {
	Vault     string            `json:"vault"`
	Databases []sqlDatabaseDecl `json:"databases"`
	Users     []sqlUserDecl     `json:"users"`
}

type sqlAdmin interface {
	EnsureDatabase(ctx context.Context, db sqlDatabaseDecl) error
	DeleteDatabase(ctx context.Context, name string) error
	EnsureUser(ctx context.Context, user sqlUserDecl, password string) error
	DeleteUser(ctx context.Context, name string) error
	Grant(ctx context.Context, user, database string, privileges []string) error
}

type sqlLister interface {
	ListDatabases(ctx context.Context) ([]string, error)
	ListUsers(ctx context.Context) ([]string, error)
}

type sqlTLSReloader interface {
	ReloadTLS(ctx context.Context) error
}

type sqlAdminFactory func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error)

type sqlProvider struct {
	*simpleProvider
	adminFactory     sqlAdminFactory
	postgresRootCert string
	broker           *credentials.Broker
}

// leaseBroker lazily builds the short-lived credential broker from the provider's
// store and secret service. It returns nil when either dependency is missing.
func (p *sqlProvider) leaseBroker() *credentials.Broker {
	if p == nil || p.simpleProvider == nil || p.st == nil || p.sec == nil {
		return nil
	}
	if p.broker == nil {
		p.broker = credentials.NewBroker(p.st, p.sec)
	}
	return p.broker
}

func parseSQLPrivileges(raw json.RawMessage) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []string{"ALL"}, nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		var single string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, errors.New("privileges doit être une chaîne ou une liste de chaînes")
		}
		for _, part := range strings.Split(single, ",") {
			if p := strings.TrimSpace(part); p != "" {
				list = append(list, p)
			}
		}
	}
	if len(list) == 0 {
		return []string{"ALL"}, nil
	}
	for _, p := range list {
		if !sqlPrivilegeRE.MatchString(strings.TrimSpace(p)) {
			return nil, fmt.Errorf("privilège SQL invalide: %q", p)
		}
	}
	return list, nil
}

func validateSQLIdentifier(kind, name string) error {
	if !sqlIdentRE.MatchString(name) {
		return fmt.Errorf("%s SQL invalide: %q", kind, name)
	}
	return nil
}

func parseSQLSpec(raw json.RawMessage) (sqlSpec, error) {
	var spec sqlSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec SQL invalide: %w", err)
		}
	}
	for _, db := range spec.Databases {
		if err := validateSQLIdentifier("nom de base", db.Name); err != nil {
			return spec, err
		}
		if db.Owner != "" {
			if err := validateSQLIdentifier("propriétaire de base", db.Owner); err != nil {
				return spec, err
			}
		}
	}
	for _, user := range spec.Users {
		if err := validateSQLIdentifier("nom d'utilisateur", user.Name); err != nil {
			return spec, err
		}
		for _, db := range user.Databases {
			if err := validateSQLIdentifier("base de données", db); err != nil {
				return spec, err
			}
		}
		if _, err := parseSQLPrivileges(user.Privileges); err != nil {
			return spec, err
		}
		mode, err := normalizeCredentialMode(user.CredentialMode)
		if err != nil {
			return spec, err
		}
		if mode == credentialModeLease && user.PasswordSecret != "" {
			return spec, fmt.Errorf("utilisateur %q : credentialMode \"lease\" ne peut pas référencer un passwordSecret", user.Name)
		}
	}
	return spec, nil
}

func sqlPort(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func stringSliceFromAny(v any) []string {
	switch list := v.(type) {
	case []string:
		return append([]string(nil), list...)
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func stringSet(list []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range list {
		out[s] = true
	}
	return out
}

func (p *sqlProvider) revealSQLVaultSecret(ctx context.Context, r domain.Resource, vault domain.Resource, name string) (string, error) {
	if !vaultSecretNameRE.MatchString(name) {
		return "", fmt.Errorf("nom de secret invalide: %s", name)
	}
	ref := vault.SecretRefs[name]
	if ref == "" {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q", name, vault.Name)
	}
	plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q: %w", name, vault.Name, err)
	}
	return string(plain), nil
}

func (p *sqlProvider) validateSQLSecrets(ctx context.Context, r domain.Resource, spec sqlSpec) error {
	needsVault := false
	for _, user := range spec.Users {
		if user.PasswordSecret != "" {
			needsVault = true
			break
		}
	}
	if !needsVault {
		return nil
	}
	vault, err := p.findVaultResource(ctx, r, spec.Vault)
	if err != nil {
		return err
	}
	for _, user := range spec.Users {
		if user.PasswordSecret != "" {
			if _, err := p.revealSQLVaultSecret(ctx, r, vault, user.PasswordSecret); err != nil {
				return err
			}
		}
	}
	return nil
}

func mergeRefs(existing, updated map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range updated {
		out[k] = v
	}
	return out
}

func preserveSQLOutputMetadata(r domain.Resource, out map[string]any) map[string]any {
	merged := copyOutputs(out)
	for _, key := range []string{"sqlManagedDatabases", "sqlManagedUsers", "sqlManagedLeases", "adminUsername"} {
		if _, ok := merged[key]; !ok {
			if v, ok := r.Outputs[key]; ok {
				merged[key] = v
			}
		}
	}
	return merged
}

func (p *sqlProvider) reconcileSQL(ctx context.Context, r domain.Resource, out map[string]any, refs map[string]string) (map[string]any, map[string]string, error) {
	spec, err := parseSQLSpec(r.Spec)
	if err != nil {
		return nil, nil, err
	}
	outputs := preserveSQLOutputMetadata(r, out)
	prevDBs := stringSliceFromAny(r.Outputs["sqlManagedDatabases"])
	prevUsers := stringSliceFromAny(r.Outputs["sqlManagedUsers"])
	if len(spec.Databases) == 0 && len(spec.Users) == 0 && len(prevDBs) == 0 && len(prevUsers) == 0 {
		return outputs, refs, nil
	}
	var vault domain.Resource
	needsVault := false
	for _, user := range spec.Users {
		if user.PasswordSecret != "" {
			needsVault = true
			break
		}
	}
	if needsVault {
		vault, err = p.findVaultResource(ctx, r, spec.Vault)
		if err != nil {
			return nil, nil, err
		}
	}
	mergedRefs := mergeRefs(r.SecretRefs, refs)
	managedLeases := stringMapFromAny(r.Outputs["sqlManagedLeases"])
	if managedLeases == nil {
		managedLeases = map[string]string{}
	}
	var leaseBroker *credentials.Broker
	passwords := map[string]string{}
	for _, user := range spec.Users {
		if user.PasswordSecret != "" {
			password, err := p.revealSQLVaultSecret(ctx, r, vault, user.PasswordSecret)
			if err != nil {
				return nil, nil, err
			}
			passwords[user.Name] = password
			continue
		}
		mode, err := normalizeCredentialMode(user.CredentialMode)
		if err != nil {
			return nil, nil, err
		}
		refKey := "user-" + user.Name
		if mode == credentialModeLease {
			if leaseBroker == nil {
				leaseBroker = p.leaseBroker()
				if leaseBroker == nil {
					return nil, nil, errors.New("credentialMode \"lease\" requiert le broker de credentials")
				}
			}
			// static -> lease switch: drop the old generated static secret ref.
			if ref := mergedRefs[refKey]; ref != "" {
				_ = p.sec.Delete(ctx, r.TenantUID, ref)
				delete(mergedRefs, refKey)
			}
			lease, active, err := leaseBroker.ActiveLease(ctx, r.UID, user.Name)
			if err != nil {
				return nil, nil, err
			}
			if !active {
				issued, err := leaseBroker.Issue(ctx, r.TenantUID, r.UID, user.Name, credentials.DefaultLeaseTTL)
				if err != nil {
					return nil, nil, err
				}
				lease = issued.Lease
				passwords[user.Name] = issued.Password
			} else {
				plain, err := p.sec.Reveal(ctx, r.TenantUID, lease.SecretRef)
				if err != nil {
					return nil, nil, fmt.Errorf("lease pour l'utilisateur %q introuvable: %w", user.Name, err)
				}
				passwords[user.Name] = string(plain)
			}
			managedLeases[user.Name] = lease.UID
			continue
		}
		// lease -> static switch: revoke the tracked lease and delete its secret.
		if leaseUID := managedLeases[user.Name]; leaseUID != "" {
			if leaseBroker == nil {
				leaseBroker = p.leaseBroker()
			}
			if leaseBroker != nil {
				if err := leaseBroker.Revoke(ctx, leaseUID); err != nil && !errors.Is(err, store.ErrNotFound) {
					return nil, nil, fmt.Errorf("révocation du lease %q: %w", user.Name, err)
				}
			}
			delete(managedLeases, user.Name)
		}
		if existing := mergedRefs[refKey]; existing != "" {
			plain, err := p.sec.Reveal(ctx, r.TenantUID, existing)
			if err != nil {
				return nil, nil, fmt.Errorf("secret généré pour l'utilisateur %q introuvable: %w", user.Name, err)
			}
			passwords[user.Name] = string(plain)
			continue
		}
		val, err := password()
		if err != nil {
			return nil, nil, err
		}
		ref := "secret://" + r.UID + "/" + refKey
		if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(val)); err != nil {
			if plain, rerr := p.sec.Reveal(ctx, r.TenantUID, ref); rerr == nil {
				val = string(plain)
			} else {
				return nil, nil, err
			}
		}
		mergedRefs[refKey] = ref
		passwords[user.Name] = val
	}
	adminRef := mergedRefs["password"]
	if adminRef == "" {
		return nil, nil, errors.New("mot de passe administrateur SQL introuvable dans les secretRefs")
	}
	adminPassPlain, err := p.sec.Reveal(ctx, r.TenantUID, adminRef)
	if err != nil {
		return nil, nil, fmt.Errorf("mot de passe administrateur SQL introuvable: %w", err)
	}
	host, _ := outputs["host"].(string)
	if host == "" {
		host = "127.0.0.1"
	}
	port := sqlPort(outputs["port"])
	if port <= 0 {
		return nil, nil, errors.New("port SQL introuvable dans les sorties")
	}
	adminUser, _ := outputs["adminUsername"].(string)
	if adminUser == "" {
		adminUser, _ = outputs["username"].(string)
	}
	if adminUser == "" {
		if p.typ.Kind == "mysql" || p.typ.Kind == "mariadb" {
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
	admin, connectedUser, err := openSQLAdminForResource(ctx, factory, p.typ.Kind, net.JoinHostPort(host, strconv.Itoa(port)), adminUser, string(adminPassPlain))
	if err != nil {
		return nil, nil, err
	}
	adminUser = connectedUser
	if updater, ok := admin.(interface {
		EnsureSuperuser(context.Context, string, string) error
	}); ok && adminUser != "minicloud_admin" {
		if err := updater.EnsureSuperuser(ctx, "minicloud_admin", string(adminPassPlain)); err != nil {
			return nil, nil, fmt.Errorf("création administrateur SQL dédié: %w", err)
		}
		if closer, ok := admin.(io.Closer); ok {
			_ = closer.Close()
		}
		admin, err = factory(ctx, p.typ.Kind, net.JoinHostPort(host, strconv.Itoa(port)), "minicloud_admin", string(adminPassPlain))
		if err != nil {
			return nil, nil, fmt.Errorf("connexion administrateur SQL dédié: %w", err)
		}
		adminUser = "minicloud_admin"
	}
	if adminUser == "minicloud_admin" {
		outputs["adminUsername"] = "minicloud_admin"
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	desiredDBs := map[string]bool{}
	for _, db := range spec.Databases {
		desiredDBs[db.Name] = true
		if err := admin.EnsureDatabase(ctx, db); err != nil {
			return nil, nil, fmt.Errorf("base SQL %q: %w", db.Name, err)
		}
	}
	desiredUsers := map[string]bool{}
	for _, user := range spec.Users {
		desiredUsers[user.Name] = true
		if err := admin.EnsureUser(ctx, user, passwords[user.Name]); err != nil {
			return nil, nil, fmt.Errorf("utilisateur SQL %q: %w", user.Name, err)
		}
		privs, err := parseSQLPrivileges(user.Privileges)
		if err != nil {
			return nil, nil, err
		}
		for _, database := range user.Databases {
			if err := admin.Grant(ctx, user.Name, database, privs); err != nil {
				return nil, nil, fmt.Errorf("privilèges SQL pour %q sur %q: %w", user.Name, database, err)
			}
		}
	}
	for _, oldDB := range prevDBs {
		if !desiredDBs[oldDB] {
			if err := admin.DeleteDatabase(ctx, oldDB); err != nil {
				return nil, nil, fmt.Errorf("suppression base SQL %q: %w", oldDB, err)
			}
		}
	}
	for _, oldUser := range prevUsers {
		if !desiredUsers[oldUser] {
			if err := admin.DeleteUser(ctx, oldUser); err != nil {
				return nil, nil, fmt.Errorf("suppression utilisateur SQL %q: %w", oldUser, err)
			}
			// Revoke and delete the short-lived credential material for a removed
			// lease-mode user.
			if leaseUID := managedLeases[oldUser]; leaseUID != "" {
				if leaseBroker == nil {
					leaseBroker = p.leaseBroker()
				}
				if leaseBroker != nil {
					if err := leaseBroker.Revoke(ctx, leaseUID); err != nil && !errors.Is(err, store.ErrNotFound) {
						return nil, nil, fmt.Errorf("révocation du lease %q: %w", oldUser, err)
					}
				}
				delete(managedLeases, oldUser)
			}
		}
	}
	dbNames := make([]string, 0, len(spec.Databases))
	for _, db := range spec.Databases {
		dbNames = append(dbNames, db.Name)
	}
	userNames := make([]string, 0, len(spec.Users))
	for _, user := range spec.Users {
		userNames = append(userNames, user.Name)
	}
	outputs["sqlManagedDatabases"] = dbNames
	outputs["sqlManagedUsers"] = userNames
	outputs["sqlManagedLeases"] = managedLeases
	return outputs, mergedRefs, nil
}

func (p *sqlProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parseSQLSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if err := p.validateSQLSecrets(ctx, r, spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs, mergedRefs, err := p.reconcileSQL(ctx, r, out, refs)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if p.simpleProvider != nil && p.simpleProvider.stateDir != "" && (p.typ.Kind == "postgresql" || p.typ.Kind == "mysql" || p.typ.Kind == "mariadb") {
		startNativeTLSReload(p.stateDir, r, p.sec, p.typ.Kind, outputs, mergedRefs, p.adminFactory)
	}
	return status, outputs, mergedRefs, nil
}

func (p *sqlProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	spec, err := parseSQLSpec(r.Spec)
	if err != nil {
		return status, err
	}
	if len(spec.Databases) == 0 && len(spec.Users) == 0 {
		return status, nil
	}
	adminRef := r.SecretRefs["password"]
	if adminRef == "" {
		status.Health = "Degraded"
		return status, nil
	}
	adminPass, err := p.sec.Reveal(ctx, r.TenantUID, adminRef)
	if err != nil {
		status.Health = "Degraded"
		return status, nil
	}
	host, _ := r.Outputs["host"].(string)
	if host == "" {
		host = "127.0.0.1"
	}
	port := sqlPort(r.Outputs["port"])
	if port <= 0 {
		status.Health = "Degraded"
		return status, nil
	}
	adminUser, _ := r.Outputs["adminUsername"].(string)
	if adminUser == "" {
		adminUser, _ = r.Outputs["username"].(string)
	}
	if adminUser == "" {
		if p.typ.Kind == "mysql" || p.typ.Kind == "mariadb" {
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
	admin, _, err := openSQLAdminForResource(ctx, factory, p.typ.Kind, net.JoinHostPort(host, strconv.Itoa(port)), adminUser, string(adminPass))
	if err != nil {
		return status, err
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	lister, ok := admin.(sqlLister)
	if !ok {
		return status, nil
	}
	dbs, err := lister.ListDatabases(ctx)
	if err != nil {
		return status, err
	}
	users, err := lister.ListUsers(ctx)
	if err != nil {
		return status, err
	}
	dbSet, userSet := stringSet(dbs), stringSet(users)
	for _, db := range spec.Databases {
		if !dbSet[db.Name] {
			status.Health = "Degraded"
		}
	}
	for _, user := range spec.Users {
		if !userSet[user.Name] {
			status.Health = "Degraded"
		}
	}
	return status, nil
}

func (p *sqlProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		// Force-rotate lease-mode users: revoke their active leases and delete
		// the old secret material so the reconcile below issues fresh short-lived
		// credentials. Static users are reconciled with the latest KeyVault
		// secrets, and the container database admin password is left untouched
		// (existing data volumes would not accept a change).
		rCopy, err := p.revokeLeaseModeForRotation(ctx, r)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		return p.Apply(ctx, op, rCopy)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

// revokeLeaseModeForRotation revokes every active lease-mode credential tracked
// for the resource and returns a resource copy whose sqlManagedLeases output no
// longer references them, so a subsequent reconcile issues fresh leases.
func (p *sqlProvider) revokeLeaseModeForRotation(ctx context.Context, r domain.Resource) (domain.Resource, error) {
	spec, err := parseSQLSpec(r.Spec)
	if err != nil {
		return r, err
	}
	managed := stringMapFromAny(r.Outputs["sqlManagedLeases"])
	leaseMode := map[string]bool{}
	for _, user := range spec.Users {
		if user.PasswordSecret != "" {
			continue
		}
		mode, err := normalizeCredentialMode(user.CredentialMode)
		if err != nil {
			return r, err
		}
		if mode == credentialModeLease {
			leaseMode[user.Name] = true
		}
	}
	broker := p.leaseBroker()
	for name, leaseUID := range managed {
		if !leaseMode[name] || leaseUID == "" {
			continue
		}
		if broker == nil {
			return r, errors.New("credentialMode \"lease\" requiert le broker de credentials")
		}
		if err := broker.Revoke(ctx, leaseUID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return r, fmt.Errorf("révocation du lease %q: %w", name, err)
		}
		delete(managed, name)
	}
	rCopy := r
	rCopy.Outputs = copyOutputs(r.Outputs)
	rCopy.Outputs["sqlManagedLeases"] = managed
	return rCopy, nil
}

const (
	postgresReloadSQL = "SELECT pg_reload_conf()"
	mysqlReloadSQL    = "FLUSH SSL"
	mysqlFallbackSQL  = "RELOAD"
)

func reloadNativeSQLTLS(ctx context.Context, factory sqlAdminFactory, engine, addr, user, password, rootCert string) error {
	if factory == nil {
		root := rootCert
		factory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
			return openSQLAdminWithRoot(ctx, engine, addr, user, password, root)
		}
	}
	admin, err := factory(ctx, engine, addr, user, password)
	if err != nil {
		return err
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	reloader, ok := admin.(sqlTLSReloader)
	if !ok {
		return fmt.Errorf("rechargement TLS non supporté pour %s", engine)
	}
	reloadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return reloader.ReloadTLS(reloadCtx)
}

func isPermanentSQLAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "password authentication failed") ||
		strings.Contains(msg, "authentication failed") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "role") && strings.Contains(msg, "not found")
}

// openSQLAdminForResource connects with the resource's recorded admin identity
// and falls back to the dedicated minicloud_admin role when older/partial state
// lost the adminUsername output. Dedicated admin uses the same secret ref as
// the initial bootstrap administrator.
func openSQLAdminForResource(ctx context.Context, factory sqlAdminFactory, engine, addr, adminUser, password string) (sqlAdmin, string, error) {
	candidates := []string{adminUser}
	if engine == "postgresql" || engine == "postgres" || engine == "" {
		if adminUser != "minicloud_admin" {
			candidates = append(candidates, "minicloud_admin")
		}
	}
	var lastErr error
	for _, candidate := range candidates {
		var admin sqlAdmin
		err := retryTransient(ctx, func() error {
			opened, openErr := factory(ctx, engine, addr, candidate, password)
			if openErr != nil {
				if isPermanentSQLAuthError(openErr) {
					return permanentError{openErr}
				}
				return openErr
			}
			admin = opened
			return nil
		})
		if err == nil && admin != nil {
			return admin, candidate, nil
		}
		lastErr = err
		if err == nil {
			err = errors.New("connexion SQL vide")
			lastErr = err
		}
		if !isPermanentSQLAuthError(err) || candidate == candidates[len(candidates)-1] {
			return nil, candidate, lastErr
		}
	}
	return nil, adminUser, lastErr
}

func openSQLAdmin(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
	return openSQLAdminWithRoot(ctx, engine, addr, user, password, "")
}

func openSQLAdminWithRoot(ctx context.Context, engine, addr, user, password, rootCert string) (sqlAdmin, error) {
	switch engine {
	case "mysql", "mariadb":
		return newMySQLAdmin(ctx, addr, user, password, rootCert)
	case "postgresql", "postgres", "":
		return newPostgresAdmin(ctx, addr, user, password, rootCert)
	default:
		return nil, fmt.Errorf("moteur SQL non supporté: %s", engine)
	}
}

func quotePGIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteSQLLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func quoteMySQLLiteral(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

type postgresAdmin struct {
	conn             *pgx.Conn
	addr, user, pass string
	rootCert         string
}

func (a *postgresAdmin) EnsureSuperuser(ctx context.Context, name, password string) error {
	if err := validateSQLIdentifier("nom d'administrateur", name); err != nil {
		return err
	}
	stmt := "DO $$ BEGIN " +
		"IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '" + strings.ReplaceAll(name, "'", "''") + "') THEN " +
		"CREATE ROLE " + quotePGIdent(name) + " WITH LOGIN SUPERUSER PASSWORD " + quoteSQLLiteral(password) + "; " +
		"ELSE ALTER ROLE " + quotePGIdent(name) + " WITH LOGIN SUPERUSER PASSWORD " + quoteSQLLiteral(password) + "; END IF; END $$;"
	_, err := a.conn.Exec(ctx, stmt)
	return err
}

func postgresAdminDSN(addr, user, password, database, rootCert string) string {
	u := &url.URL{Scheme: "postgres", User: url.UserPassword(user, password), Host: addr, Path: "/" + database}
	q := u.Query()
	q.Set("sslmode", "verify-full")
	if rootCert != "" {
		q.Set("sslrootcert", rootCert)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func newPostgresAdmin(ctx context.Context, addr, user, password, rootCert string) (sqlAdmin, error) {
	conn, err := pgx.Connect(ctx, postgresAdminDSN(addr, user, password, "postgres", rootCert))
	if err != nil {
		return nil, fmt.Errorf("connexion PostgreSQL: %w", err)
	}
	return &postgresAdmin{conn: conn, addr: addr, user: user, pass: password, rootCert: rootCert}, nil
}

func (a *postgresAdmin) connectDatabase(ctx context.Context, database string) (*pgx.Conn, error) {
	return pgx.Connect(ctx, postgresAdminDSN(a.addr, a.user, a.pass, database, a.rootCert))
}

func (a *postgresAdmin) Close() error { return a.conn.Close(context.Background()) }

func (a *postgresAdmin) ReloadTLS(ctx context.Context) error {
	if a == nil || a.conn == nil {
		return errors.New("connexion PostgreSQL indisponible")
	}
	_, err := a.conn.Exec(ctx, postgresReloadSQL)
	return err
}

func (a *postgresAdmin) EnsureDatabase(ctx context.Context, db sqlDatabaseDecl) error {
	if err := validateSQLIdentifier("nom de base", db.Name); err != nil {
		return err
	}
	var exists bool
	if err := a.conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", db.Name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	stmt := "CREATE DATABASE " + quotePGIdent(db.Name)
	if db.Owner != "" {
		stmt += " OWNER " + quotePGIdent(db.Owner)
	}
	if db.Encoding != "" {
		if !sqlIdentRE.MatchString(db.Encoding) {
			return fmt.Errorf("encodage SQL invalide: %q", db.Encoding)
		}
		stmt += " ENCODING " + quoteSQLLiteral(db.Encoding)
	}
	if db.Collation != "" {
		stmt += " LC_COLLATE " + quoteSQLLiteral(db.Collation)
	}
	_, err := a.conn.Exec(ctx, stmt)
	return err
}

func (a *postgresAdmin) DeleteDatabase(ctx context.Context, name string) error {
	if err := validateSQLIdentifier("nom de base", name); err != nil {
		return err
	}
	_, err := a.conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quotePGIdent(name))
	return err
}

func (a *postgresAdmin) EnsureUser(ctx context.Context, user sqlUserDecl, password string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", user.Name); err != nil {
		return err
	}
	var exists bool
	if err := a.conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)", user.Name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		_, err := a.conn.Exec(ctx, "ALTER ROLE "+quotePGIdent(user.Name)+" WITH LOGIN PASSWORD "+quoteSQLLiteral(password))
		return err
	}
	_, err := a.conn.Exec(ctx, "CREATE ROLE "+quotePGIdent(user.Name)+" WITH LOGIN PASSWORD "+quoteSQLLiteral(password))
	return err
}

func (a *postgresAdmin) DeleteUser(ctx context.Context, name string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", name); err != nil {
		return err
	}
	_, err := a.conn.Exec(ctx, "DROP ROLE IF EXISTS "+quotePGIdent(name))
	return err
}

func (a *postgresAdmin) Grant(ctx context.Context, user, database string, privileges []string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", user); err != nil {
		return err
	}
	if err := validateSQLIdentifier("nom de base", database); err != nil {
		return err
	}
	privs, err := parseSQLPrivileges(mustJSONStrings(privileges))
	if err != nil {
		return err
	}
	var dbPrivs, objectPrivs []string
	for _, raw := range privs {
		base := strings.ToUpper(strings.TrimSpace(raw))
		switch base {
		case "ALL", "ALL PRIVILEGES":
			dbPrivs = append(dbPrivs, "ALL PRIVILEGES")
			objectPrivs = append(objectPrivs, "ALL PRIVILEGES")
		case "CONNECT", "CREATE", "TEMPORARY", "TEMP":
			dbPrivs = append(dbPrivs, base)
		default:
			objectPrivs = append(objectPrivs, base)
		}
	}
	if len(dbPrivs) > 0 {
		if _, err := a.conn.Exec(ctx, "GRANT "+strings.Join(dbPrivs, ", ")+" ON DATABASE "+quotePGIdent(database)+" TO "+quotePGIdent(user)); err != nil {
			return err
		}
	}
	if len(objectPrivs) > 0 {
		targetConn, err := a.connectDatabase(ctx, database)
		if err != nil {
			return err
		}
		defer targetConn.Close(context.Background())
		if _, err := targetConn.Exec(ctx, "GRANT "+strings.Join(objectPrivs, ", ")+" ON ALL TABLES IN SCHEMA public TO "+quotePGIdent(user)); err != nil {
			return err
		}
		if _, err := targetConn.Exec(ctx, "ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT "+strings.Join(objectPrivs, ", ")+" ON TABLES TO "+quotePGIdent(user)); err != nil {
			return err
		}
	}
	return nil
}

func (a *postgresAdmin) ListDatabases(ctx context.Context) ([]string, error) {
	rows, err := a.conn.Query(ctx, "SELECT datname FROM pg_database")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (a *postgresAdmin) ListUsers(ctx context.Context) ([]string, error) {
	rows, err := a.conn.Query(ctx, "SELECT rolname FROM pg_roles")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func mustJSONStrings(list []string) json.RawMessage {
	raw, _ := json.Marshal(list)
	return raw
}

type mysqlAdmin struct {
	db *sql.DB
}

var mysqlTLSMu sync.Mutex

func registerMySQLInternalTLS(rootCert string) (string, error) {
	if strings.TrimSpace(rootCert) == "" {
		return "true", nil
	}
	raw, err := os.ReadFile(rootCert)
	if err != nil {
		return "", err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return "", errors.New("bundle de confiance MySQL invalide")
	}
	name := "minicloud-internal-" + fmt.Sprintf("%x", sha256Bytes(raw))[:12]
	mysqlTLSMu.Lock()
	defer mysqlTLSMu.Unlock()
	if err := mysqlDriver.RegisterTLSConfig(name, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: "127.0.0.1"}); err != nil {
		return "", err
	}
	return name, nil
}

func sha256Bytes(raw []byte) []byte {
	sum := sha256.Sum256(raw)
	return sum[:]
}

func newMySQLAdmin(ctx context.Context, addr, user, password, rootCert string) (sqlAdmin, error) {
	tlsName, err := registerMySQLInternalTLS(rootCert)
	if err != nil {
		return nil, fmt.Errorf("TLS MySQL: %w", err)
	}
	cfg := mysqlDriver.Config{User: user, Passwd: password, Net: "tcp", Addr: addr, AllowNativePasswords: true, TLSConfig: tlsName}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("connexion MySQL: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connexion MySQL: %w", err)
	}
	return &mysqlAdmin{db: db}, nil
}

func (a *mysqlAdmin) Close() error { return a.db.Close() }

func (a *mysqlAdmin) ReloadTLS(ctx context.Context) error {
	if a == nil || a.db == nil {
		return errors.New("connexion MariaDB indisponible")
	}
	if _, err := a.db.ExecContext(ctx, mysqlReloadSQL); err == nil {
		return nil
	}
	_, err := a.db.ExecContext(ctx, mysqlFallbackSQL)
	return err
}

func quoteMySQLIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (a *mysqlAdmin) EnsureDatabase(ctx context.Context, db sqlDatabaseDecl) error {
	if err := validateSQLIdentifier("nom de base", db.Name); err != nil {
		return err
	}
	stmt := "CREATE DATABASE IF NOT EXISTS " + quoteMySQLIdent(db.Name)
	if db.Charset != "" {
		if !sqlIdentRE.MatchString(db.Charset) {
			return fmt.Errorf("charset SQL invalide: %q", db.Charset)
		}
		stmt += " CHARACTER SET " + db.Charset
	}
	if db.Collation != "" {
		if !sqlIdentRE.MatchString(db.Collation) {
			return fmt.Errorf("collation SQL invalide: %q", db.Collation)
		}
		stmt += " COLLATE " + db.Collation
	}
	_, err := a.db.ExecContext(ctx, stmt)
	return err
}

func (a *mysqlAdmin) DeleteDatabase(ctx context.Context, name string) error {
	if err := validateSQLIdentifier("nom de base", name); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+quoteMySQLIdent(name))
	return err
}

func (a *mysqlAdmin) EnsureUser(ctx context.Context, user sqlUserDecl, password string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", user.Name); err != nil {
		return err
	}
	account := quoteMySQLLiteral(user.Name) + "@'%'"
	if _, err := a.db.ExecContext(ctx, "CREATE USER IF NOT EXISTS "+account+" IDENTIFIED BY "+quoteMySQLLiteral(password)); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, "ALTER USER "+account+" IDENTIFIED BY "+quoteMySQLLiteral(password))
	return err
}

func (a *mysqlAdmin) DeleteUser(ctx context.Context, name string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", name); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, "DROP USER IF EXISTS "+quoteMySQLLiteral(name)+"@'%'")
	return err
}

func (a *mysqlAdmin) Grant(ctx context.Context, user, database string, privileges []string) error {
	if err := validateSQLIdentifier("nom d'utilisateur", user); err != nil {
		return err
	}
	if err := validateSQLIdentifier("nom de base", database); err != nil {
		return err
	}
	privs, err := parseSQLPrivileges(mustJSONStrings(privileges))
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, "GRANT "+strings.Join(privs, ", ")+" ON "+quoteMySQLIdent(database)+".* TO "+quoteMySQLLiteral(user)+"@'%'")
	return err
}

func (a *mysqlAdmin) ListDatabases(ctx context.Context) ([]string, error) {
	rows, err := a.db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (a *mysqlAdmin) ListUsers(ctx context.Context) ([]string, error) {
	rows, err := a.db.QueryContext(ctx, "SELECT user FROM mysql.user")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
