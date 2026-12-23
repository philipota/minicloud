package dbstudio

import (
	"fmt"
	"regexp"
	"strings"
)

var bridgeSchemaRE = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// MigrationSQL returns the PostgreSQL DDL for the LibreDB governance contract
// v1 in schema. The schema name is restricted to a safe lowercase identifier.
func MigrationSQL(schema string) (string, error) {
	schema = strings.TrimSpace(schema)
	if !bridgeSchemaRE.MatchString(schema) {
		return "", fmt.Errorf("dbstudio: invalid governance schema %q", schema)
	}
	return fmt.Sprintf(contractMigrationTemplate, schema), nil
}

const contractMigrationTemplate = `
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'libredb_platform') THEN
    CREATE ROLE libredb_platform NOLOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'libredb_studio') THEN
    CREATE ROLE libredb_studio NOLOGIN;
  END IF;
END $$;

CREATE SCHEMA IF NOT EXISTS "%[1]s";
GRANT USAGE ON SCHEMA "%[1]s" TO libredb_platform, libredb_studio;

CREATE TABLE IF NOT EXISTS "%[1]s".connection (
  connection_id text PRIMARY KEY CHECK (connection_id ~ '^[a-z0-9-]{1,64}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128),
  engine text NOT NULL CHECK (engine ~ '^[a-z][a-z0-9]{0,31}$'),
  environment text CHECK (environment IN ('production','staging','development','local','other')),
  group_name text CHECK (char_length(group_name) BETWEEN 1 AND 64),
  color text CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
  read_secret text NOT NULL CHECK (read_secret ~ '^lsb[1-9][0-9]*\.[0-9a-f]{16}\.'),
  write_secret text CHECK (write_secret ~ '^lsb[1-9][0-9]*\.[0-9a-f]{16}\.'),
  mcp_enabled boolean NOT NULL DEFAULT false,
  updated_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS "%[1]s".grant_entry (
  subject text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 512),
  connection_id text NOT NULL CHECK (connection_id ~ '^[a-z0-9-]{1,64}$') REFERENCES "%[1]s".connection(connection_id) ON DELETE CASCADE,
  level text NOT NULL CHECK (level IN ('read','write')),
  expires_at timestamptz,
  downgraded boolean NOT NULL DEFAULT false,
  granted_at timestamptz NOT NULL,
  PRIMARY KEY (subject, connection_id)
);

CREATE TABLE IF NOT EXISTS "%[1]s".setting_entry (
  key text PRIMARY KEY CHECK (key ~ '^[a-z][A-Za-z0-9]*(\.[a-z][A-Za-z0-9]*)+$'),
  value jsonb NOT NULL,
  updated_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS "%[1]s".session_revocation (
  subject text PRIMARY KEY CHECK (char_length(subject) BETWEEN 1 AND 512),
  revoked_before timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS "%[1]s".seal_canary (
  kid text PRIMARY KEY CHECK (kid ~ '^[0-9a-f]{16}$'),
  envelope text NOT NULL CHECK (envelope ~ '^lsb[1-9][0-9]*\.[0-9a-f]{16}\.'),
  created_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS "%[1]s".query_event (
  event_id uuid PRIMARY KEY,
  started_at timestamptz NOT NULL,
  finished_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  contract_version smallint NOT NULL,
  studio_instance text NOT NULL CHECK (char_length(studio_instance) BETWEEN 1 AND 128),
  subject text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 512),
  username text CHECK (char_length(username) <= 320),
  session_role text NOT NULL CHECK (session_role IN ('admin','user')),
  connection_id text NOT NULL CHECK (char_length(connection_id) BETWEEN 1 AND 64),
  connection_name text CHECK (char_length(connection_name) <= 128),
  engine text CHECK (engine ~ '^[a-z][a-z0-9]{0,31}$'),
  access_level text CHECK (access_level IN ('read','write')),
  source text NOT NULL CHECK (source ~ '^[a-z][a-z-]{0,31}$'),
  statement_type text NOT NULL CHECK (statement_type IN ('SELECT','INSERT','UPDATE','DELETE','DDL','OTHER')),
  explain text CHECK (explain IN ('plan','analyze')),
  statement_capture text NOT NULL CHECK (statement_capture IN ('none','redacted','full')),
  statement text CHECK (octet_length(statement) <= 65536),
  statement_truncated boolean NOT NULL DEFAULT false,
  statement_fingerprint text CHECK (statement_fingerprint ~ '^[0-9a-f]{64}$'),
  unit_index integer CHECK (unit_index >= 0),
  row_count bigint CHECK (row_count >= 0),
  duration_ms integer NOT NULL CHECK (duration_ms >= 0),
  status text NOT NULL CHECK (status IN ('success','error','cancelled','refused')),
  error_code text CHECK (char_length(error_code) <= 64),
  error_message text CHECK (char_length(error_message) <= 1000),
  correlation_id text CHECK (char_length(correlation_id) <= 128),
  transaction_id text CHECK (char_length(transaction_id) <= 128),
  transaction_outcome text CHECK (transaction_outcome ~ '^[a-z][a-z-]{0,31}$'),
  client_ip inet,
  CONSTRAINT query_event_time_order CHECK (finished_at >= started_at),
  CONSTRAINT query_event_not_future CHECK (started_at <= received_at + interval '5 minutes'),
  CONSTRAINT query_event_capture_none CHECK (statement_capture <> 'none' OR (statement IS NULL AND statement_fingerprint IS NULL)),
  CONSTRAINT query_event_error_text_full_only CHECK (statement_capture = 'full' OR error_message IS NULL),
  CONSTRAINT query_event_resolved CHECK (status = 'refused' OR (engine IS NOT NULL AND access_level IS NOT NULL))
);

CREATE TABLE IF NOT EXISTS "%[1]s".studio_instance (
  instance_id text PRIMARY KEY CHECK (instance_id ~ '^[A-Za-z0-9._:-]{1,128}$'),
  studio_version text NOT NULL CHECK (char_length(studio_version) BETWEEN 1 AND 64),
  supported_contracts smallint[] NOT NULL DEFAULT '{}' CHECK (cardinality(supported_contracts) <= 16),
  contract_version smallint NOT NULL,
  keyring_kids text[] NOT NULL DEFAULT '{}' CHECK (cardinality(keyring_kids) <= 16),
  listener_state text NOT NULL CHECK (listener_state IN ('listening','reconnecting','polling','deaf')),
  last_notification_at timestamptz,
  snapshot_loaded_at timestamptz,
  skipped jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(skipped) = 'array' AND jsonb_array_length(skipped) <= 500),
  sink jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(sink) = 'object'),
  canary jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(canary) = 'object'),
  started_at timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE OR REPLACE VIEW "%[1]s".contract WITH (security_barrier = true, security_invoker = false) AS
  SELECT 1::smallint AS version, 'current'::text AS status, NULL::timestamptz AS sunset_after, 'libredb_bridge'::text AS notify_channel;

CREATE OR REPLACE VIEW "%[1]s".connections_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT connection_id, name, engine, environment, group_name, color, definition, read_secret, write_secret, mcp_enabled, updated_at
  FROM "%[1]s".connection;

CREATE OR REPLACE VIEW "%[1]s".grants_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT subject, connection_id, level, expires_at, downgraded, granted_at FROM "%[1]s".grant_entry;

CREATE OR REPLACE VIEW "%[1]s".settings_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT key, value, updated_at FROM "%[1]s".setting_entry;

CREATE OR REPLACE VIEW "%[1]s".session_revocations_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT subject, revoked_before FROM "%[1]s".session_revocation;

CREATE OR REPLACE VIEW "%[1]s".seal_canary_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT kid, envelope, created_at FROM "%[1]s".seal_canary;

CREATE OR REPLACE VIEW "%[1]s".query_events_v1 WITH (security_barrier = true, security_invoker = false, check_option = local) AS
  SELECT event_id, started_at, finished_at, contract_version, studio_instance, subject, username, session_role,
         connection_id, connection_name, engine, access_level, source, statement_type, explain, statement_capture,
         statement, statement_truncated, statement_fingerprint, unit_index, row_count, duration_ms, status,
         error_code, error_message, correlation_id, transaction_id, transaction_outcome, client_ip
  FROM "%[1]s".query_event WHERE contract_version = 1;
ALTER VIEW "%[1]s".query_events_v1 ALTER COLUMN contract_version SET DEFAULT 1;

CREATE OR REPLACE VIEW "%[1]s".studio_instances_v1 WITH (security_barrier = true, security_invoker = false) AS
  SELECT instance_id, studio_version, supported_contracts, contract_version, keyring_kids, listener_state,
         last_notification_at, snapshot_loaded_at, skipped, sink, canary, started_at, last_seen_at
  FROM "%[1]s".studio_instance;

CREATE OR REPLACE FUNCTION "%[1]s".notify_bridge() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_notify('libredb_bridge', json_build_object('v', 1, 'kind', TG_ARGV[0])::text);
  RETURN NULL;
END $$;

DROP TRIGGER IF EXISTS connection_notify ON "%[1]s".connection;
CREATE TRIGGER connection_notify AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "%[1]s".connection FOR EACH STATEMENT EXECUTE FUNCTION "%[1]s".notify_bridge('connections');
DROP TRIGGER IF EXISTS grant_notify ON "%[1]s".grant_entry;
CREATE TRIGGER grant_notify AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "%[1]s".grant_entry FOR EACH STATEMENT EXECUTE FUNCTION "%[1]s".notify_bridge('grants');
DROP TRIGGER IF EXISTS setting_notify ON "%[1]s".setting_entry;
CREATE TRIGGER setting_notify AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "%[1]s".setting_entry FOR EACH STATEMENT EXECUTE FUNCTION "%[1]s".notify_bridge('settings');
DROP TRIGGER IF EXISTS revocation_notify ON "%[1]s".session_revocation;
CREATE TRIGGER revocation_notify AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "%[1]s".session_revocation FOR EACH STATEMENT EXECUTE FUNCTION "%[1]s".notify_bridge('revocations');
DROP TRIGGER IF EXISTS canary_notify ON "%[1]s".seal_canary;
CREATE TRIGGER canary_notify AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "%[1]s".seal_canary FOR EACH STATEMENT EXECUTE FUNCTION "%[1]s".notify_bridge('canary');

CREATE OR REPLACE FUNCTION "%[1]s".trim_query_events(p_retention_days integer DEFAULT NULL, p_batch integer DEFAULT 10000)
RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER AS $$
DECLARE
  days integer;
  batch integer;
  deleted bigint;
BEGIN
  days := COALESCE(p_retention_days, 90);
  IF days < 7 THEN days := 7; END IF;
  batch := COALESCE(p_batch, 10000);
  IF batch < 1 THEN batch := 1; END IF;
  IF batch > 100000 THEN batch := 100000; END IF;
  WITH old AS (
    SELECT event_id FROM "%[1]s".query_event
    WHERE started_at < now() - make_interval(days => days)
    ORDER BY started_at ASC LIMIT batch
  ), removed AS (
    DELETE FROM "%[1]s".query_event q USING old WHERE q.event_id = old.event_id RETURNING 1
  ) SELECT count(*) INTO deleted FROM removed;
  RETURN deleted;
END $$;

GRANT SELECT ON "%[1]s".contract, "%[1]s".connections_v1, "%[1]s".grants_v1, "%[1]s".settings_v1, "%[1]s".session_revocations_v1, "%[1]s".seal_canary_v1 TO libredb_platform, libredb_studio;
GRANT INSERT ON "%[1]s".query_events_v1 TO libredb_studio;
GRANT SELECT, INSERT, UPDATE ON "%[1]s".studio_instances_v1 TO libredb_studio;
GRANT SELECT ON "%[1]s".query_event, "%[1]s".studio_instance TO libredb_platform;
GRANT DELETE ON "%[1]s".studio_instance TO libredb_platform;
GRANT EXECUTE ON FUNCTION "%[1]s".trim_query_events(integer, integer) TO libredb_platform;
GRANT SELECT, INSERT, UPDATE, DELETE ON "%[1]s".connection, "%[1]s".grant_entry, "%[1]s".setting_entry, "%[1]s".session_revocation, "%[1]s".seal_canary TO libredb_platform;
GRANT USAGE ON SCHEMA "%[1]s" TO libredb_platform, libredb_studio;
`
