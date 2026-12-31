package providers

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/dbstudio/contract"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type dbStudioSpec struct {
	GovernanceDatabase string `json:"governanceDatabase"`
	Schema             string `json:"schema"`
	InstanceID         string `json:"instanceId"`
	StudioURL          string `json:"studioUrl"`
	OIDCIssuer         string `json:"oidcIssuer"`
	Host               string `json:"host"`
	Exposure           string `json:"exposure"`
}

var dbStudioIdentifierRE = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
var dbStudioInstanceRE = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type dbStudioSQLAdmin interface {
	Exec(ctx context.Context, sql string, args ...any) error
	Close(ctx context.Context) error
}

type pgxDBStudioAdmin struct{ conn *pgx.Conn }

func (a *pgxDBStudioAdmin) Exec(ctx context.Context, sql string, args ...any) error {
	_, err := a.conn.Exec(ctx, sql, args...)
	return err
}

func (a *pgxDBStudioAdmin) Close(ctx context.Context) error { return a.conn.Close(ctx) }

type dbStudioConnectFunc func(ctx context.Context, dsn string) (dbStudioSQLAdmin, error)

func defaultDBStudioConnect(ctx context.Context, dsn string) (dbStudioSQLAdmin, error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &pgxDBStudioAdmin{conn: conn}, nil
}

type dbstudioProvider struct {
	*simpleProvider
	connect dbStudioConnectFunc
}

func newDBStudioProvider(rt cloudruntime.Runtime, sec *secrets.Service, st *store.Store, stateDir string) *dbstudioProvider {
	plans := []catalog.Plan{
		{Name: "small", CPUMillicores: 250, MemoryMB: 512, StorageGB: 5},
		{Name: "medium", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 20},
	}
	sp := &simpleProvider{
		rt:       rt,
		sec:      sec,
		st:       st,
		stateDir: stateDir,
		image:    images.LibreDBStudio250,
		port:     cloudruntime.Port{Name: "http", ContainerPort: 3000, Protocol: "tcp"},
		volume:   cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
		plans:    plans,
	}
	dp := &dbstudioProvider{simpleProvider: sp, connect: defaultDBStudioConnect}
	sp.prepare = dp.prepare
	sp.bridges = dp.sqlBridges
	// The studio runs in the isolated rootless pod. It reaches the governance
	// PostgreSQL through the rootless host-loopback mapping and is published
	// through the pod TLS sidecar with an internal-CA certificate.
	sp.hostLoopback = true
	rtType := applyServiceMetadata(catalog.ResourceType{
		Provider: "dbstudio", Kind: "studio", Name: "MiniCloud Database Studio",
		Versions: []string{"v1"},
		SpecSchema: serviceSpecSchema("dbstudio", "studio", map[string]any{
			"governanceDatabase": map[string]any{"type": "string"},
			"schema":             map[string]any{"type": "string"},
			"instanceId":         map[string]any{"type": "string"},
			"studioUrl":          map[string]any{"type": "string"},
			"oidcIssuer":         map[string]any{"type": "string"},
		}),
		Plans:   plans,
		Actions: []string{"restart", "backup", "restore"},
	})
	sp.typ = rtType
	return dp
}

func validateDBStudioSpec(raw json.RawMessage) (dbStudioSpec, error) {
	var spec dbStudioSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec dbstudio invalide: %w", err)
		}
	}
	spec.GovernanceDatabase = strings.TrimSpace(spec.GovernanceDatabase)
	if spec.GovernanceDatabase == "" {
		return spec, errors.New("spec.governanceDatabase requis (nom de la ressource sql/postgresql)")
	}
	spec.Schema = strings.TrimSpace(spec.Schema)
	if spec.Schema == "" {
		spec.Schema = contract.Schema
	}
	if !dbStudioIdentifierRE.MatchString(spec.Schema) {
		return spec, fmt.Errorf("spec.schema invalide: %q", spec.Schema)
	}
	spec.InstanceID = strings.TrimSpace(spec.InstanceID)
	if spec.InstanceID != "" && !dbStudioInstanceRE.MatchString(spec.InstanceID) {
		return spec, fmt.Errorf("spec.instanceId invalide: %q", spec.InstanceID)
	}
	return spec, nil
}

// sqlBridges exposes local SQL resources to Studio through pod-local plaintext
// listeners backed by TLS bridges to the rootless host-loopback alias. Studio
// rejects link-local destinations such as 169.254.1.2, so it dials 127.0.0.1
// inside its own pod while the bridge verifies the SQL server's internal CA
// certificate over the host-loopback path.
func (p *dbstudioProvider) sqlBridges(ctx context.Context, r domain.Resource, _ map[string]string, _ map[string]string, _ map[string]string) ([]cloudruntime.TCPTLSBridge, error) {
	if p.st == nil {
		return nil, nil
	}
	items, err := p.st.ListResources(ctx, r.TenantUID, "", "")
	if err != nil {
		return nil, err
	}
	governanceDBs := map[string]bool{}
	for _, item := range items {
		if item.Provider != "dbstudio" || item.Type != "studio" {
			continue
		}
		if uid := dbStudioOutputString(item.Outputs, "governanceDatabaseUid", ""); uid != "" {
			governanceDBs[uid] = true
		}
	}
	seenPorts := map[int]bool{}
	bridges := make([]cloudruntime.TCPTLSBridge, 0)
	for _, item := range items {
		if item.Provider != "sql" || governanceDBs[item.UID] {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(item.Type)) {
		case "postgresql", "postgres", "mysql", "mariadb":
		default:
			continue
		}
		publishedHost := strings.TrimSpace(fmt.Sprint(item.Outputs["host"]))
		if !isLoopbackHost(publishedHost) {
			continue
		}
		port := dbStudioOutputInt(item.Outputs, "port")
		if port <= 0 || port > 65535 || seenPorts[port] {
			continue
		}
		serverName := dbStudioOutputString(item.Outputs, "internalHost", "localhost")
		sum := sha256.Sum256([]byte(item.UID))
		var alpn []string
		kind := strings.ToLower(strings.TrimSpace(item.Type))
		if kind == "postgresql" || kind == "postgres" {
			// PostgreSQL 17 direct-TLS accepts the connection only with the
			// postgresql ALPN protocol when no SSLRequest precedes the handshake.
			alpn = []string{"postgresql"}
		}
		bridges = append(bridges, cloudruntime.TCPTLSBridge{
			Name:       "sql-" + hex.EncodeToString(sum[:4]),
			ListenPort: port,
			TargetHost: cloudruntime.RootlessHostLoopbackAddr,
			TargetPort: port,
			ServerName: serverName,
			ALPN:       alpn,
		})
		seenPorts[port] = true
	}
	return bridges, nil
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

func (p *dbstudioProvider) governanceDatabase(ctx context.Context, r domain.Resource, ref string) (domain.Resource, error) {
	if p.st == nil {
		return domain.Resource{}, errors.New("store indisponible pour trouver la base de gouvernance")
	}
	items, err := p.st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return domain.Resource{}, err
	}
	for _, item := range items {
		if item.Provider != "sql" || item.Type != "postgresql" {
			continue
		}
		if item.Name == ref || item.UID == ref {
			return item, nil
		}
	}
	return domain.Resource{}, fmt.Errorf("base de gouvernance PostgreSQL introuvable: %s", ref)
}

func ensureDBStudioSecret(ctx context.Context, sec *secrets.Service, r domain.Resource, refs map[string]string, key string, generate func() (string, error)) (string, string, error) {
	if existing := strings.TrimSpace(r.SecretRefs[key]); existing != "" {
		if raw, err := sec.Reveal(ctx, r.TenantUID, existing); err == nil {
			refs[key] = existing
			return existing, string(raw), nil
		}
	}
	value, err := generate()
	if err != nil {
		return "", "", err
	}
	ref := r.SecretRefs[key]
	if ref == "" {
		ref = "secret://" + r.UID + "/" + key
	}
	if _, err := sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(value)); err != nil {
		if raw, rerr := sec.Reveal(ctx, r.TenantUID, ref); rerr == nil {
			refs[key] = ref
			return ref, string(raw), nil
		}
		return "", "", err
	}
	refs[key] = ref
	return ref, value, nil
}

func ensureDBStudioSecretValue(ctx context.Context, sec *secrets.Service, r domain.Resource, refs map[string]string, key, value string) (string, error) {
	if existing := strings.TrimSpace(r.SecretRefs[key]); existing != "" {
		if raw, err := sec.Reveal(ctx, r.TenantUID, existing); err == nil && string(raw) == value {
			refs[key] = existing
			return existing, nil
		}
		if _, err := sec.Rotate(ctx, r.TenantUID, existing, []byte(value)); err == nil {
			refs[key] = existing
			return existing, nil
		}
	}
	ref := r.SecretRefs[key]
	if ref == "" {
		ref = "secret://" + r.UID + "/" + key
	}
	if _, err := sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(value)); err != nil {
		if raw, rerr := sec.Reveal(ctx, r.TenantUID, ref); rerr == nil && string(raw) == value {
			refs[key] = ref
			return ref, nil
		}
		if _, rerr := sec.Rotate(ctx, r.TenantUID, ref, []byte(value)); rerr == nil {
			refs[key] = ref
			return ref, nil
		}
		return "", err
	}
	refs[key] = ref
	return ref, nil
}

func randomStrongSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func dbStudioStorageSchema(tenantUID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(tenantUID)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		name = "tenant"
	}
	const prefix = "libredb_storage_"
	if len(name) > 63-len(prefix) {
		name = name[:63-len(prefix)]
	}
	if name[0] < 'a' || name[0] > 'z' {
		name = "t_" + name
		if len(name) > 63-len(prefix) {
			name = name[:63-len(prefix)]
		}
	}
	return prefix + name
}

func dbStudioTenantIdentifier(r domain.Resource) string {
	if value := strings.TrimSpace(r.TenantUID); value != "" {
		return value
	}
	return strings.TrimSpace(r.Tenant)
}

func dbStudioPublicBase(stateDir string) string {
	if raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json")); err == nil {
		var cfg struct {
			PublicURL string `json:"publicUrl"`
		}
		if json.Unmarshal(raw, &cfg) == nil {
			if base := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/"); base != "" {
				return base
			}
		}
	}
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv("MINICLOUD_PUBLIC_URL")), "/"); base != "" {
		return base
	}
	return "https://cloud." + providerInternalDomain(stateDir)
}

func dbStudioResolveStudioURL(spec dbStudioSpec, tenantUID, stateDir string) (string, error) {
	raw := strings.TrimSpace(spec.StudioURL)
	if raw == "" {
		host := strings.TrimSpace(spec.Host)
		if host == "" {
			domainName := providerInternalDomain(stateDir)
			tenant := strings.ToLower(strings.TrimSpace(tenantUID))
			if tenant == "" {
				host = "db." + domainName
			} else {
				host = "db." + tenant + "." + domainName
			}
		}
		if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
			raw = host
		} else {
			raw = "https://" + host
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("URL Studio invalide: %q", raw)
	}
	return strings.TrimRight(raw, "/"), nil
}

func dbStudioPostgresURL(host string, port int, user, password, database string, sslRootCert string) string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port)),
		Path:   "/" + database,
	}
	q := u.Query()
	q.Set("sslmode", "verify-full")
	if strings.TrimSpace(sslRootCert) != "" {
		q.Set("sslrootcert", strings.TrimSpace(sslRootCert))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func dbStudioOutputString(outputs map[string]any, key, fallback string) string {
	if value, ok := outputs[key].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func dbStudioOutputInt(outputs map[string]any, key string) int {
	value, _ := outputs[key]
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

func (p *dbstudioProvider) prepare(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, bindings *[]cloudruntime.SecretBinding, refs map[string]string) (map[string]any, error) {
	if p == nil || p.sec == nil || p.st == nil {
		return nil, errors.New("dbstudio: secrets/store indisponibles")
	}
	spec, err := validateDBStudioSpec(r.Spec)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(env["MINICLOUD_INTERNAL_HOST"]) == "" {
		return nil, errors.New("dbstudio: hôte interne indisponible")
	}
	gov, err := p.governanceDatabase(ctx, r, spec.GovernanceDatabase)
	if err != nil {
		return nil, err
	}
	adminRef := strings.TrimSpace(gov.SecretRefs["password"])
	if adminRef == "" {
		return nil, errors.New("dbstudio: secret administrateur de la base de gouvernance introuvable")
	}
	adminPassRaw, err := p.sec.Reveal(ctx, gov.TenantUID, adminRef)
	if err != nil {
		return nil, fmt.Errorf("dbstudio: secret administrateur de la base de gouvernance indisponible: %w", err)
	}
	adminPass := string(adminPassRaw)
	adminUser := dbStudioOutputString(gov.Outputs, "username", "app")
	dbName := dbStudioOutputString(gov.Outputs, "database", gov.Name)
	if strings.TrimSpace(dbName) == "" {
		return nil, errors.New("dbstudio: nom de base de gouvernance introuvable")
	}
	secHost := dbStudioOutputString(gov.Outputs, "host", "127.0.0.1")
	secPort := dbStudioOutputInt(gov.Outputs, "port")
	if secPort <= 0 {
		secPort = dbStudioOutputInt(gov.Outputs, "internalPort")
	}
	if secPort <= 0 {
		return nil, errors.New("dbstudio: port de la base de gouvernance introuvable")
	}
	internalHost := dbStudioOutputString(gov.Outputs, "internalHost", secHost)
	internalPort := dbStudioOutputInt(gov.Outputs, "internalPort")
	if internalPort <= 0 {
		internalPort = secPort
	}

	_, platformPass, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "governancePassword", randomStrongSecret)
	if err != nil {
		return nil, err
	}
	_, studioPass, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "studioPassword", randomStrongSecret)
	if err != nil {
		return nil, err
	}
	_, storagePass, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "storagePassword", randomStrongSecret)
	if err != nil {
		return nil, err
	}
	_, oidcSecret, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "oidcClientSecret", func() (string, error) { return auth.NewRandomToken(32) })
	if err != nil {
		return nil, err
	}
	_, sealerPrivRaw, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "sealerPrivateKey", func() (string, error) {
		key, gerr := ecdh.X25519().GenerateKey(rand.Reader)
		if gerr != nil {
			return "", gerr
		}
		return base64.RawURLEncoding.EncodeToString(key.Bytes()), nil
	})
	if err != nil {
		return nil, err
	}
	_, jwtSecret, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "jwtSecret", randomStrongSecret)
	if err != nil {
		return nil, err
	}
	_, storageKey, err := ensureDBStudioSecret(ctx, p.sec, r, refs, "storageEncryptionKey", randomStrongSecret)
	if err != nil {
		return nil, err
	}
	sealerPrivateRaw, err := base64.RawURLEncoding.DecodeString(sealerPrivRaw)
	if err != nil || len(sealerPrivateRaw) != 32 {
		return nil, errors.New("dbstudio: clé privée de scellement invalide")
	}
	sealerKey, err := ecdh.X25519().NewPrivateKey(sealerPrivateRaw)
	if err != nil {
		return nil, errors.New("dbstudio: clé privée de scellement invalide")
	}
	sealerPub := sealerKey.PublicKey().Bytes()
	kidSum := sha256.Sum256(sealerPub)
	sealerKid := hex.EncodeToString(kidSum[:8])
	sealerPublicB64 := base64.RawURLEncoding.EncodeToString(sealerPub)
	keyringRaw, _ := json.Marshal(map[string]any{"version": 1, "keys": []string{base64.RawURLEncoding.EncodeToString(sealerPrivateRaw)}})

	tenantUID := dbStudioTenantIdentifier(r)
	storageSchema := dbStudioStorageSchema(tenantUID)
	if !dbStudioIdentifierRE.MatchString(storageSchema) {
		return nil, fmt.Errorf("dbstudio: schéma de stockage invalide %q", storageSchema)
	}
	instanceID := spec.InstanceID
	if instanceID == "" {
		instanceID = "studio-" + strings.ToLower(strings.TrimSpace(tenantUID))
	}
	studioURL, err := dbStudioResolveStudioURL(spec, tenantUID, p.stateDir)
	if err != nil {
		return nil, err
	}
	issuer := strings.TrimSpace(spec.OIDCIssuer)
	if issuer == "" {
		issuer = strings.TrimRight(dbStudioPublicBase(p.stateDir), "/") + "/identity/" + url.PathEscape(tenantUID) + "/v1"
	}
	redirectURI := studioURL + "/api/auth/oidc/callback"

	hostRootCert := ""
	if strings.TrimSpace(p.stateDir) != "" {
		hostRootCert = filepath.Join(p.stateDir, "pki", "trust-bundle.pem")
	}
	governanceHost := secHost
	if ip := net.ParseIP(secHost); secHost == "localhost" || (ip != nil && ip.IsLoopback()) {
		governanceHost = cloudruntime.RootlessHostLoopbackAddr
	}
	// The admin migration runs from the control plane on the host, so it must
	// dial the real loopback address. Only in-pod clients use the rootless
	// pasta host-loopback address (169.254.1.2).
	adminAddr := net.JoinHostPort(secHost, strconv.Itoa(secPort))
	adminDSN := postgresAdminDSN(adminAddr, adminUser, adminPass, dbName, hostRootCert)
	connect := p.connect
	if connect == nil {
		connect = defaultDBStudioConnect
	}
	admin, err := connect(ctx, adminDSN)
	if err != nil {
		return nil, fmt.Errorf("dbstudio: connexion administrateur PostgreSQL: %w", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()

	roleSQL := []string{
		`DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'libredb_platform') THEN CREATE ROLE libredb_platform NOLOGIN; END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'libredb_studio') THEN CREATE ROLE libredb_studio NOLOGIN; END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'libredb_storage') THEN CREATE ROLE libredb_storage NOLOGIN; END IF;
END $$;`,
		`ALTER ROLE libredb_platform WITH LOGIN PASSWORD ` + quoteSQLLiteral(platformPass),
		`ALTER ROLE libredb_studio WITH LOGIN PASSWORD ` + quoteSQLLiteral(studioPass),
		`ALTER ROLE libredb_storage WITH LOGIN PASSWORD ` + quoteSQLLiteral(storagePass),
	}
	for _, stmt := range roleSQL {
		if err := admin.Exec(ctx, stmt); err != nil {
			return nil, fmt.Errorf("dbstudio: initialisation des rôles PostgreSQL: %w", err)
		}
	}
	migration, err := contract.MigrationSQL(spec.Schema)
	if err != nil {
		return nil, err
	}
	if err := admin.Exec(ctx, migration); err != nil {
		return nil, fmt.Errorf("dbstudio: migration du schéma de gouvernance: %w", err)
	}
	storageSQL := []string{
		`CREATE SCHEMA IF NOT EXISTS ` + quotePGIdent(storageSchema) + ` AUTHORIZATION libredb_storage`,
		`GRANT CONNECT ON DATABASE ` + quotePGIdent(dbName) + ` TO libredb_platform, libredb_studio, libredb_storage`,
		`GRANT USAGE, CREATE ON SCHEMA ` + quotePGIdent(storageSchema) + ` TO libredb_storage`,
	}
	for _, stmt := range storageSQL {
		if err := admin.Exec(ctx, stmt); err != nil {
			return nil, fmt.Errorf("dbstudio: préparation du stockage PostgreSQL: %w", err)
		}
	}

	// The control plane (publisher/reconciler) runs on the host and dials the
	// real loopback address, while the Studio container reaches the same
	// listener through the rootless pasta host-loopback alias.
	hostGovernanceDSN := dbStudioPostgresURL(secHost, secPort, "libredb_platform", platformPass, dbName, hostRootCert)
	if _, err := ensureDBStudioSecretValue(ctx, p.sec, r, refs, "governanceDsn", hostGovernanceDSN); err != nil {
		return nil, err
	}
	studioRootCert := "/etc/minicloud/ca/trust-bundle.pem"
	_ = internalHost
	_ = internalPort
	studioGovURL := dbStudioPostgresURL(governanceHost, secPort, "libredb_studio", studioPass, dbName, studioRootCert)
	studioStorageURL := dbStudioPostgresURL(governanceHost, secPort, "libredb_storage", storagePass, dbName, studioRootCert)

	// Managed OIDC client used by LibreDB Studio.
	hash, err := auth.HashSecret(oidcSecret)
	if err != nil {
		return nil, err
	}
	client, err := p.st.EnsureDBStudioClient(ctx, r.TenantUID, hash, redirectURI)
	if err != nil {
		return nil, err
	}
	storedClient, err := p.st.GetOAuthClient(ctx, r.TenantUID, client.ClientID)
	if err == nil && (strings.TrimSpace(storedClient.SecretHash) == "" || !auth.VerifySecret(storedClient.SecretHash, oidcSecret)) {
		if err := p.st.UpdateOAuthClientSecret(ctx, r.TenantUID, client.ClientID, hash); err != nil {
			return nil, err
		}
	}
	for _, role := range []domain.AppRole{
		{Role: "user", Description: "Utilisateur DB Studio"},
		{Role: "admin", Description: "Administrateur DB Studio"},
	} {
		if err := p.st.CreateAppRole(ctx, r.TenantUID, client.ClientID, role.Role, role.Description); err != nil && !errors.Is(err, store.ErrConflict) {
			return nil, err
		}
	}
	if _, gerr := p.st.GetGroupByName(ctx, r.TenantUID, "admins"); gerr == nil {
		if err := p.st.CreateAppRoleMapping(ctx, r.TenantUID, client.ClientID, "admins", "admin"); err != nil && !errors.Is(err, store.ErrConflict) {
			return nil, err
		}
	}

	tenantCfg := dbStudioTenantConfig{
		Enabled: true, StudioURL: studioURL, GovernanceSchema: spec.Schema,
		InstanceID: instanceID, SealerKID: sealerKid, SealerPublicKey: sealerPublicB64,
		OIDCClientID: "minicloud-dbstudio",
	}
	if err := p.writeTenantConfig(ctx, r.TenantUID, tenantCfg); err != nil {
		return nil, err
	}

	env["NEXT_PUBLIC_AUTH_PROVIDER"] = "oidc"
	env["OIDC_ISSUER"] = issuer
	env["OIDC_CLIENT_ID"] = "minicloud-dbstudio"
	env["OIDC_PUBLIC_URL"] = studioURL
	env["OIDC_SCOPE"] = "openid profile email"
	env["OIDC_ROLE_CLAIM"] = "roles"
	env["OIDC_ADMIN_ROLES"] = "admin"
	env["OIDC_USER_ROLES"] = "user"
	env["OIDC_PROMPT"] = "omit"
	env["OIDC_AUTO_REDIRECT"] = "true"
	env["AUTH_COOKIE_SECURE"] = "true"
	env["AUTH_SESSION_TTL_SECONDS"] = "900"
	env["GOVERNANCE_SOURCE"] = "postgres"
	env["GOVERNANCE_POSTGRES_SCHEMA"] = spec.Schema
	env["GOVERNANCE_INSTANCE_ID"] = instanceID
	env["GOVERNANCE_PRIVATE_KEYS_FILE"] = "/run/minicloud/secrets/libredb_keyring.json"
	env["GOVERNANCE_ALLOWED_ENGINES"] = "postgres,mysql"
	env["GOVERNANCE_REFRESH_MS"] = "30000"
	env["GOVERNANCE_MAX_STALENESS_MS"] = "120000"
	env["STORAGE_PROVIDER"] = "postgres"
	env["STORAGE_POSTGRES_SCHEMA"] = storageSchema
	env["ALLOW_CUSTOM_CONNECTIONS"] = "false"
	env["LIBREDB_AGENT_ENABLED"] = "false"
	env["LIBREDB_MCP_ENABLED"] = "false"
	env["LIBREDB_EMBEDDED_SAMPLE"] = "false"
	env["NODE_EXTRA_CA_CERTS"] = studioRootCert
	env["HOSTNAME"] = "0.0.0.0"
	env["PORT"] = "3000"

	secretEnv["OIDC_CLIENT_SECRET"] = oidcSecret
	secretEnv["GOVERNANCE_POSTGRES_URL"] = studioGovURL
	secretEnv["STORAGE_POSTGRES_URL"] = studioStorageURL
	secretEnv["STORAGE_ENCRYPTION_KEY"] = storageKey
	secretEnv["JWT_SECRET"] = jwtSecret

	keyringRef, err := ensureDBStudioSecretValue(ctx, p.sec, r, refs, "keyring", string(keyringRaw))
	if err != nil {
		return nil, err
	}
	*bindings = append(*bindings, cloudruntime.SecretBinding{
		Name: "keyring", Ref: keyringRef, Mode: 0o400, Path: "libredb_keyring.json", ReloadMode: "container-restart",
	})
	outputs := map[string]any{
		"studioUrl": studioURL, "oidcIssuer": issuer, "oidcClientId": "minicloud-dbstudio",
		"governanceDatabase": gov.Name, "governanceDatabaseUid": gov.UID, "database": dbName,
		"sealerKid": sealerKid, "sealerPublicKey": sealerPublicB64,
		"governanceSchema": spec.Schema, "storageSchema": storageSchema,
		"instanceId": instanceID,
	}
	return outputs, nil
}

type dbStudioTenantConfig struct {
	Enabled          bool   `json:"enabled"`
	StudioURL        string `json:"studioUrl,omitempty"`
	GovernanceSchema string `json:"governanceSchema,omitempty"`
	InstanceID       string `json:"instanceId,omitempty"`
	SealerKID        string `json:"sealerKid,omitempty"`
	SealerPublicKey  string `json:"sealerPublicKey,omitempty"`
	OIDCClientID     string `json:"oidcClientId,omitempty"`
}

func (p *dbstudioProvider) writeTenantConfig(ctx context.Context, tenantUID string, cfg dbStudioTenantConfig) error {
	if p.st == nil {
		return errors.New("store indisponible")
	}
	section := "dbstudio:" + strings.TrimSpace(tenantUID)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 4; attempt++ {
		current, gerr := p.st.GetSetting(ctx, section)
		var existing dbStudioTenantConfig
		version := int64(0)
		if gerr == nil {
			version = current.Version
			_ = json.Unmarshal(current.Value, &existing)
			if existing == cfg {
				return nil
			}
		} else if !errors.Is(gerr, store.ErrNotFound) {
			return gerr
		}
		uerr := p.st.UpdateSettingIfVersion(ctx, domain.Setting{Section: section, Value: raw, UpdatedBy: "dbstudio-deployer"}, version)
		if uerr == nil {
			return nil
		}
		if errors.Is(uerr, store.ErrStaleGeneration) || errors.Is(uerr, store.ErrNotFound) {
			continue
		}
		return uerr
	}
	return errors.New("dbstudio: mise à jour de la configuration tenant concurrente")
}

func (p *dbstudioProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if _, err := validateDBStudioSpec(r.Spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	return p.simpleProvider.Apply(ctx, op, r)
}

func registerDBStudioProvider(cat *catalog.Registry, res *resources.Service, rt cloudruntime.Runtime, sec *secrets.Service, st *store.Store, stateDir string) error {
	dp := newDBStudioProvider(rt, sec, st, stateDir)
	if err := cat.Register(dp.typ); err != nil {
		return err
	}
	res.RegisterProvider("dbstudio", "studio", dp)
	return nil
}
