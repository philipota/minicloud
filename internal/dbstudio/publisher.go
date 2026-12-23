package dbstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReadCredential is the plaintext read-only database credential used only
// while sealing the lsb1 envelope. It must never be logged or persisted in
// clear text.
type ReadCredential struct {
	User     string
	Password string
}

// GovernanceConfig configures the PostgreSQL governance source and the Studio
// public sealing key. DSNs are never exposed through API responses.
type GovernanceConfig struct {
	DSN       string
	Schema    string
	StudioURL string
	KID       string
	PublicKey []byte
	Now       func() time.Time
}

// GovernanceDSN reads the optional governance PostgreSQL DSN from the server
// environment (inline or from a file). An empty value disables publishing.
func GovernanceDSN() string {
	dsn := strings.TrimSpace(os.Getenv("MINICLOUD_DBSTUDIO_GOVERNANCE_DSN"))
	if file := strings.TrimSpace(os.Getenv("MINICLOUD_DBSTUDIO_GOVERNANCE_DSN_FILE")); file != "" && dsn == "" {
		if raw, err := os.ReadFile(file); err == nil {
			dsn = strings.TrimSpace(string(raw))
		}
	}
	return dsn
}

// RuntimeGovernanceConfig reads the optional governance DSN from the server
// environment. An empty DSN disables publishing while keeping DB Studio
// configuration/read-only projection APIs available.
func RuntimeGovernanceConfig(kid string, publicKey []byte) GovernanceConfig {
	dsn := GovernanceDSN()
	schema := strings.TrimSpace(os.Getenv("MINICLOUD_DBSTUDIO_SCHEMA"))
	if schema == "" {
		schema = "bridge"
	}
	return GovernanceConfig{
		DSN: dsn, Schema: schema, KID: kid, PublicKey: publicKey,
		StudioURL: strings.TrimSpace(os.Getenv("MINICLOUD_DBSTUDIO_URL")),
	}
}

type Publisher struct {
	pool      *pgxpool.Pool
	schema    string
	studioURL string
	kid       string
	publicKey []byte
	now       func() time.Time
}

func OpenPublisher(ctx context.Context, cfg GovernanceConfig) (*Publisher, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, errors.New("dbstudio: governance DSN not configured")
	}
	schema := strings.TrimSpace(cfg.Schema)
	if !bridgeSchemaRE.MatchString(schema) {
		return nil, fmt.Errorf("dbstudio: invalid governance schema %q", schema)
	}
	if len(cfg.PublicKey) != 32 {
		return nil, errors.New("dbstudio: 32-byte X25519 public key required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("dbstudio: open governance database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("dbstudio: ping governance database: %w", err)
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Publisher{pool: pool, schema: schema, studioURL: strings.TrimRight(strings.TrimSpace(cfg.StudioURL), "/"), kid: strings.TrimSpace(cfg.KID), publicKey: append([]byte(nil), cfg.PublicKey...), now: nowFn}, nil
}

func (p *Publisher) Close() {
	if p != nil && p.pool != nil {
		p.pool.Close()
	}
}

func (p *Publisher) Migrate(ctx context.Context) error {
	sql, err := MigrationSQL(p.schema)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, sql)
	return err
}

func quoteSchema(schema string) string { return `"` + strings.ReplaceAll(schema, `"`, `""`) + `"` }

// Apply publishes connections and read-only grants in one transaction. Stale
// connections/grants disappear atomically so Studio sees one coherent snapshot.
func (p *Publisher) Apply(ctx context.Context, tenantUID string, projection Projection, credentials map[string]ReadCredential) error {
	if p == nil || p.pool == nil {
		return errors.New("dbstudio: publisher not configured")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize publishers (for example several control-plane replicas).
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "minicloud-dbstudio:"+p.schema); err != nil {
		return err
	}
	now := p.now().UTC()
	existing, err := p.connectionEnvelopes(ctx, tx)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, conn := range projection.Connections {
		if conn.ID == "" || !validConnectionID(conn.ID) {
			return fmt.Errorf("dbstudio: invalid connection id %q", conn.ID)
		}
		definition, err := json.Marshal(conn.Definition)
		if err != nil {
			return err
		}
		envelope := ""
		if cred, ok := credentials[conn.ID]; ok && strings.TrimSpace(cred.User) != "" && cred.Password != "" {
			envelope, err = SealCredential(p.publicKey, SealBinding{ConnectionID: conn.ID, Level: "read", Engine: conn.Engine, Definition: conn.Definition}, map[string]string{"user": cred.User, "password": cred.Password})
			if err != nil {
				return fmt.Errorf("dbstudio: seal credential for %q: %w", conn.ID, err)
			}
		} else if prev, ok := existing[conn.ID]; ok && prev.Engine == conn.Engine && prev.KID == p.kid && jsonDefinitionsEqual(prev.Definition, conn.Definition) {
			// Reuse a still-valid sealed envelope without ever holding its plaintext.
			envelope = prev.Envelope
		} else {
			return fmt.Errorf("dbstudio: missing read credential for connection %q", conn.ID)
		}
		var envPtr *string
		if strings.TrimSpace(conn.Environment) != "" {
			env := conn.Environment
			envPtr = &env
		}
		var groupPtr *string
		if strings.TrimSpace(conn.Group) != "" {
			group := conn.Group
			groupPtr = &group
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`
			INSERT INTO %s.connection (connection_id, name, engine, environment, group_name, definition, read_secret, write_secret, mcp_enabled, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,NULL,false,$8)
			ON CONFLICT (connection_id) DO UPDATE SET name=EXCLUDED.name, engine=EXCLUDED.engine,
			  environment=EXCLUDED.environment, group_name=EXCLUDED.group_name, definition=EXCLUDED.definition,
			  read_secret =
			    EXCLUDED.read_secret, write_secret=NULL, mcp_enabled=false, updated_at=EXCLUDED.updated_at`,
			quoteSchema(p.schema)), conn.ID, conn.Name, conn.Engine, envPtr, groupPtr, string(definition), envelope, now); err != nil {
			return err
		}
		keep[conn.ID] = true
	}
	if len(keep) == 0 {
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.grant_entry`, quoteSchema(p.schema))); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.connection`, quoteSchema(p.schema))); err != nil {
			return err
		}
	} else {
		ids := make([]string, 0, len(keep))
		for id := range keep {
			ids = append(ids, id)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.grant_entry WHERE connection_id <> ALL($1)`, quoteSchema(p.schema)), ids); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.connection WHERE connection_id <> ALL($1)`, quoteSchema(p.schema)), ids); err != nil {
			return err
		}
	}
	// Replace grants for the tenant schema atomically.
	if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.grant_entry`, quoteSchema(p.schema))); err != nil {
		return err
	}
	for _, grant := range projection.Grants {
		if !keep[grant.ConnectionID] {
			continue
		}
		if grant.Level == "" {
			grant.Level = "read"
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`
			INSERT INTO %s.grant_entry (subject, connection_id, level, expires_at, downgraded, granted_at)
			VALUES ($1,$2,$3,$4,false,$5)
			ON CONFLICT (subject, connection_id) DO UPDATE SET level=EXCLUDED.level, expires_at=EXCLUDED.expires_at, granted_at=EXCLUDED.granted_at`,
			quoteSchema(p.schema)), grant.Subject, grant.ConnectionID, grant.Level, grant.ExpiresAt, grant.GrantedAt); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = tenantUID
	return nil
}

type existingConnection struct {
	Engine     string
	Definition map[string]any
	Envelope   string
	KID        string
}

func envelopeKID(envelope string) string {
	parts := strings.Split(envelope, ".")
	if len(parts) >= 3 && parts[0] == "lsb1" {
		return parts[1]
	}
	return ""
}

func jsonDefinitionsEqual(stored map[string]any, desired map[string]any) bool {
	a, errA := json.Marshal(stored)
	b, errB := json.Marshal(desired)
	return errA == nil && errB == nil && string(a) == string(b)
}

func (p *Publisher) connectionEnvelopes(ctx context.Context, tx pgx.Tx) (map[string]existingConnection, error) {
	rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT connection_id, engine, definition, read_secret FROM %s.connection`, quoteSchema(p.schema)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]existingConnection{}
	for rows.Next() {
		var id, engine, envelope string
		var rawDefinition []byte
		if err := rows.Scan(&id, &engine, &rawDefinition, &envelope); err != nil {
			return nil, err
		}
		var definition map[string]any
		_ = json.Unmarshal(rawDefinition, &definition)
		out[id] = existingConnection{Engine: engine, Definition: definition, Envelope: envelope, KID: envelopeKID(envelope)}
	}
	return out, rows.Err()
}

// ExistingConnections returns the currently sealed connection bindings so a
// reconciler can avoid re-generating credentials for unchanged connections.
func (p *Publisher) ExistingConnections(ctx context.Context) (map[string]ReadCredentialBinding, error) {
	if p == nil || p.pool == nil {
		return map[string]ReadCredentialBinding{}, nil
	}
	rows, err := p.pool.Query(ctx, fmt.Sprintf(`SELECT connection_id, engine, definition, read_secret FROM %s.connection`, quoteSchema(p.schema)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ReadCredentialBinding{}
	for rows.Next() {
		var id, engine, envelope string
		var raw []byte
		if err := rows.Scan(&id, &engine, &raw, &envelope); err != nil {
			return nil, err
		}
		var def map[string]any
		_ = json.Unmarshal(raw, &def)
		out[id] = ReadCredentialBinding{Engine: engine, Definition: def, Envelope: envelope, KID: envelopeKID(envelope), DefinitionJSON: string(raw)}
	}
	return out, rows.Err()
}

type ReadCredentialBinding struct {
	Engine         string
	Definition     map[string]any
	DefinitionJSON string
	Envelope       string
	KID            string
}

// ExistingGrantSubjects returns the subjects currently published in grants_v1.
func (p *Publisher) ExistingGrantSubjects(ctx context.Context) ([]string, error) {
	if p == nil || p.pool == nil {
		return nil, nil
	}
	rows, err := p.pool.Query(ctx, fmt.Sprintf(`SELECT DISTINCT subject FROM %s.grants_v1`, quoteSchema(p.schema)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var subject string
		if err := rows.Scan(&subject); err != nil {
			return nil, err
		}
		out = append(out, subject)
	}
	return out, rows.Err()
}

func (p *Publisher) PublishSettings(ctx context.Context, settings map[string]any) error {
	if p == nil || p.pool == nil {
		return errors.New("dbstudio: publisher not configured")
	}
	now := p.now().UTC()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s.setting_entry`, quoteSchema(p.schema))); err != nil {
		return err
	}
	for key, value := range settings {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.setting_entry (key, value, updated_at) VALUES ($1,$2::jsonb,$3)`, quoteSchema(p.schema)), key, string(raw), now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Publisher) PublishCanary(ctx context.Context) error {
	if p == nil || p.pool == nil {
		return errors.New("dbstudio: publisher not configured")
	}
	envelope, err := SealCredential(p.publicKey, SealBinding{ConnectionID: "canary", Level: "read", Engine: "canary", Definition: map[string]any{}}, map[string]string{"user": "libredb-canary"})
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, fmt.Sprintf(`
		INSERT INTO %s.seal_canary (kid, envelope, created_at) VALUES ($1,$2,$3)
		ON CONFLICT (kid) DO UPDATE SET envelope=EXCLUDED.envelope, created_at=EXCLUDED.created_at`,
		quoteSchema(p.schema)), p.kid, envelope, p.now().UTC())
	return err
}

func (p *Publisher) RevokeSessions(ctx context.Context, subjects []string, at time.Time) error {
	if p == nil || p.pool == nil {
		return errors.New("dbstudio: publisher not configured")
	}
	if at.IsZero() {
		at = p.now().UTC()
	}
	at = at.UTC().Truncate(time.Second)
	for _, subject := range subjects {
		subject = strings.TrimSpace(subject)
		if subject == "" {
			continue
		}
		if _, err := p.pool.Exec(ctx, fmt.Sprintf(`
			INSERT INTO %s.session_revocation (subject, revoked_before) VALUES ($1,$2)
			ON CONFLICT (subject) DO UPDATE SET revoked_before=GREATEST(%s.session_revocation.revoked_before, EXCLUDED.revoked_before)`,
			quoteSchema(p.schema), quoteSchema(p.schema)), subject, at); err != nil {
			return err
		}
	}
	return nil
}

// Status summarizes governance readiness and Studio heartbeat for API surfaces.
type Status struct {
	State            string            `json:"state"`
	ContractVersion  int               `json:"contractVersion,omitempty"`
	InstanceID       string            `json:"instanceId,omitempty"`
	ListenerState    string            `json:"listenerState,omitempty"`
	SnapshotLoadedAt *time.Time        `json:"snapshotLoadedAt,omitempty"`
	LastSeenAt       *time.Time        `json:"lastSeenAt,omitempty"`
	CanaryOK         bool              `json:"canaryOk"`
	Canary           map[string]string `json:"canary,omitempty"`
	Message          string            `json:"message,omitempty"`
}

func (p *Publisher) Status(ctx context.Context) (Status, error) {
	if p == nil || p.pool == nil {
		return Status{State: "not_configured", Message: "gouvernance DB Studio non configurée"}, nil
	}
	var version int
	var status string
	if err := p.pool.QueryRow(ctx, fmt.Sprintf(`SELECT version, status FROM %s.contract WHERE status='current' ORDER BY version DESC LIMIT 1`, quoteSchema(p.schema))).Scan(&version, &status); err != nil {
		return Status{State: "unavailable", Message: "contrat de gouvernance indisponible"}, nil
	}
	st := Status{State: "ok", ContractVersion: version}
	rows, err := p.pool.Query(ctx, fmt.Sprintf(`SELECT instance_id, listener_state, snapshot_loaded_at, last_seen_at, canary FROM %s.studio_instance ORDER BY last_seen_at DESC`, quoteSchema(p.schema)))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, listener string
			var loaded, seen *time.Time
			var canaryRaw []byte
			if rows.Scan(&id, &listener, &loaded, &seen, &canaryRaw) == nil {
				if st.InstanceID == "" {
					st.InstanceID, st.ListenerState, st.SnapshotLoadedAt, st.LastSeenAt = id, listener, loaded, seen
					_ = json.Unmarshal(canaryRaw, &st.Canary)
					break
				}
			}
		}
	}
	if st.LastSeenAt == nil || p.now().UTC().Sub(*st.LastSeenAt) > 2*time.Minute {
		st.State = "degraded"
		st.Message = "aucun heartbeat Studio récent"
	}
	if st.Canary != nil {
		st.CanaryOK = true
		for _, v := range st.Canary {
			if v != "ok" {
				st.CanaryOK = false
				st.State = "degraded"
				st.Message = "canari de scellement en échec"
				break
			}
		}
	} else {
		st.CanaryOK = false
	}
	return st, nil
}

// QueryEvent is the safe redacted projection exposed to MiniCloud audit UI.
type QueryEvent struct {
	EventID        string    `json:"eventId"`
	StartedAt      time.Time `json:"startedAt"`
	FinishedAt     time.Time `json:"finishedAt"`
	Subject        string    `json:"subject"`
	ConnectionID   string    `json:"connectionId"`
	ConnectionName string    `json:"connectionName,omitempty"`
	Engine         string    `json:"engine,omitempty"`
	Source         string    `json:"source"`
	StatementType  string    `json:"statementType"`
	Statement      string    `json:"statement,omitempty"`
	Status         string    `json:"status"`
	DurationMS     int       `json:"durationMs"`
	RowCount       *int64    `json:"rowCount,omitempty"`
	ErrorCode      string    `json:"errorCode,omitempty"`
}

func (p *Publisher) ListQueryEvents(ctx context.Context, limit int) ([]QueryEvent, error) {
	if p == nil || p.pool == nil {
		return []QueryEvent{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, fmt.Sprintf(`
		SELECT event_id::text, started_at, finished_at, subject, connection_id, COALESCE(connection_name, ''),
		       COALESCE(engine, ''), source, statement_type, COALESCE(statement, ''), status, duration_ms, row_count, COALESCE(error_code, '')
		FROM %s.query_event WHERE contract_version = 1 ORDER BY started_at DESC LIMIT $1`, quoteSchema(p.schema)), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueryEvent{}
	for rows.Next() {
		var ev QueryEvent
		if err := rows.Scan(&ev.EventID, &ev.StartedAt, &ev.FinishedAt, &ev.Subject, &ev.ConnectionID, &ev.ConnectionName, &ev.Engine, &ev.Source, &ev.StatementType, &ev.Statement, &ev.Status, &ev.DurationMS, &ev.RowCount, &ev.ErrorCode); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func validConnectionID(id string) bool {
	if len(id) < 1 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}
