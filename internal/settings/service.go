package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
)

type Section string

const (
	SectionIdentity      Section = "identity"
	SectionTLS           Section = "tls"
	SectionIngress       Section = "ingress"
	SectionBackup        Section = "backup"
	SectionRetention     Section = "retention"
	SectionQuotas        Section = "quotas"
	SectionNotifications Section = "notifications"
	SectionSecurity      Section = "security"
	SectionRuntime       Section = "runtime"
	SectionAutonomy      Section = "autonomy"
	SectionRegistry      Section = "registry"
	SectionPipelines     Section = "pipelines"
)

type Definition struct {
	Name         Section
	Title        string
	Schema       json.RawMessage
	Defaults     json.RawMessage
	SecretFields map[string]bool
}

type PlanResult struct {
	Valid   bool
	Errors  []string
	Value   json.RawMessage
	Changed bool
}

var (
	ErrUnknownSection  = errors.New("unknown section")
	ErrVersionConflict = errors.New("version conflict")
	ErrSecretWriteOnly = errors.New("secret field is write-only")
)

func schemaObj(props map[string]any, required ...string) json.RawMessage {
	if required == nil {
		required = []string{}
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required})
	return raw
}

func defaultsObj(vals map[string]any) json.RawMessage { raw, _ := json.Marshal(vals); return raw }

func Definitions() []Definition {
	return []Definition{
		{Name: SectionIdentity, Title: "Identité / OIDC", Schema: schemaObj(map[string]any{"issuer": map[string]any{"type": "string"}, "clientId": map[string]any{"type": "string"}, "clientSecret": map[string]any{"type": "string", "x-secret": true}}), Defaults: defaultsObj(map[string]any{"issuer": "", "clientId": ""}), SecretFields: map[string]bool{"clientSecret": true}},
		{Name: SectionTLS, Title: "TLS / ACME", Schema: schemaObj(map[string]any{"email": map[string]any{"type": "string"}, "mode": map[string]any{"type": "string"}}), Defaults: defaultsObj(map[string]any{"email": "", "mode": "acme"})},
		{Name: SectionIngress, Title: "Ingress", Schema: schemaObj(map[string]any{"domain": map[string]any{"type": "string"}}), Defaults: defaultsObj(map[string]any{"domain": ""})},
		{Name: SectionBackup, Title: "Sauvegardes", Schema: schemaObj(map[string]any{"destination": map[string]any{"type": "string"}, "schedule": map[string]any{"type": "string"}, "encryptionKey": map[string]any{"type": "string", "x-secret": true}}), Defaults: defaultsObj(map[string]any{"destination": "local", "schedule": "daily"}), SecretFields: map[string]bool{"encryptionKey": true}},
		{Name: SectionRetention, Title: "Rétention", Schema: schemaObj(map[string]any{"deletedRetentionDays": map[string]any{"type": "integer", "minimum": 0}}), Defaults: defaultsObj(map[string]any{"deletedRetentionDays": 7})},
		{Name: SectionQuotas, Title: "Quotas", Schema: schemaObj(map[string]any{"maxResources": map[string]any{"type": "integer"}, "maxCPUMillicores": map[string]any{"type": "integer"}, "maxMemoryMB": map[string]any{"type": "integer"}, "maxStorageGB": map[string]any{"type": "integer"}}), Defaults: defaultsObj(map[string]any{"maxResources": 100, "maxCPUMillicores": 4000, "maxMemoryMB": 8192, "maxStorageGB": 500})},
		{Name: SectionNotifications, Title: "Notifications", Schema: schemaObj(map[string]any{"url": map[string]any{"type": "string"}, "enabled": map[string]any{"type": "boolean"}}), Defaults: defaultsObj(map[string]any{"url": "", "enabled": false})},
		{Name: SectionSecurity, Title: "Sécurité", Schema: schemaObj(map[string]any{"sessionTTLMinutes": map[string]any{"type": "integer", "minimum": 1}}), Defaults: defaultsObj(map[string]any{"sessionTTLMinutes": 720})},
		{Name: SectionRuntime, Title: "Runtime", Schema: schemaObj(map[string]any{"dataDir": map[string]any{"type": "string"}, "defaultStorageClass": map[string]any{"type": "string"}}), Defaults: defaultsObj(map[string]any{"dataDir": "/var/lib/minicloud", "defaultStorageClass": "local"})},
		{Name: SectionAutonomy, Title: "Auto-administration", Schema: schemaObj(map[string]any{"reconcileIntervalSeconds": map[string]any{"type": "integer", "minimum": 5}, "autoHeal": map[string]any{"type": "boolean"}, "autoBackup": map[string]any{"type": "boolean"}, "backupIntervalHours": map[string]any{"type": "integer", "minimum": 1}, "operationRetentionDays": map[string]any{"type": "integer", "minimum": 1}}), Defaults: defaultsObj(map[string]any{"reconcileIntervalSeconds": 30, "autoHeal": true, "autoBackup": true, "backupIntervalHours": 24, "operationRetentionDays": 30})},
		{Name: SectionRegistry, Title: "MiniCloud Container Registry", Schema: schemaObj(map[string]any{"enabled": map[string]any{"type": "boolean"}, "endpoint": map[string]any{"type": "string"}, "publicExposure": map[string]any{"type": "boolean"}, "retentionKeep": map[string]any{"type": "integer", "minimum": 1}, "quotaMb": map[string]any{"type": "integer", "minimum": 1}}), Defaults: defaultsObj(map[string]any{"enabled": false, "endpoint": "", "publicExposure": false, "retentionKeep": 10, "quotaMb": 1024})},
		{Name: SectionPipelines, Title: "MiniCloud Pipelines", Schema: schemaObj(map[string]any{"enabled": map[string]any{"type": "boolean"}, "labels": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "maxConcurrent": map[string]any{"type": "integer", "minimum": 0}, "agents": map[string]any{"type": "integer", "minimum": 1, "maximum": 16}, "actionMirror": map[string]any{"type": "string"}, "defaultRef": map[string]any{"type": "string"}, "approvedRefs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}), Defaults: defaultsObj(map[string]any{"enabled": false, "labels": []string{"linux", "podman", "saas"}, "maxConcurrent": 1, "agents": 1, "actionMirror": "", "defaultRef": "v1", "approvedRefs": []string{"v1"}})},
	}
}

func Find(section Section) (Definition, bool) {
	for _, d := range Definitions() {
		if d.Name == section {
			return d, true
		}
	}
	return Definition{}, false
}

func compile(def Definition) (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("schema.json", bytes.NewReader(def.Schema)); err != nil {
		return nil, err
	}
	return compiler.Compile("schema.json")
}

type Service struct {
	store   *store.Store
	secrets *secrets.Service
}

func NewService(st *store.Store, sec *secrets.Service) *Service {
	return &Service{store: st, secrets: sec}
}

func (s *Service) Schema() map[string]any {
	out := map[string]any{}
	for _, d := range Definitions() {
		out[string(d.Name)] = map[string]any{"title": d.Title, "schema": json.RawMessage(d.Schema), "defaults": json.RawMessage(d.Defaults), "secretFields": d.SecretFields}
	}
	return out
}

func decodeMap(raw json.RawMessage) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, errors.New("invalid JSON object")
	}
	return m, nil
}

func mergeDefaults(def Definition, input map[string]any) map[string]any {
	out := map[string]any{}
	if d, err := decodeMap(def.Defaults); err == nil {
		for k, v := range d {
			out[k] = v
		}
	}
	for k, v := range input {
		out[k] = v
	}
	return out
}

func stripSecrets(def Definition, value map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range value {
		if def.SecretFields[k] {
			continue
		}
		out[k] = v
	}
	return out
}

func (s *Service) Get(ctx context.Context, section Section) (domain.Setting, error) {
	def, ok := Find(section)
	if !ok {
		return domain.Setting{}, ErrUnknownSection
	}
	st, err := s.store.GetSetting(ctx, string(section))
	if errors.Is(err, store.ErrNotFound) {
		return domain.Setting{Section: string(section), Version: 0, Value: def.Defaults}, nil
	}
	if err != nil {
		return domain.Setting{}, err
	}
	val, err := decodeMap(st.Value)
	if err != nil {
		return domain.Setting{}, err
	}
	clean := stripSecrets(def, val)
	raw, _ := json.Marshal(clean)
	st.Value = raw
	return st, nil
}

func (s *Service) Plan(ctx context.Context, section Section, raw json.RawMessage) (PlanResult, error) {
	def, ok := Find(section)
	if !ok {
		return PlanResult{}, ErrUnknownSection
	}
	input, err := decodeMap(raw)
	if err != nil {
		return PlanResult{Valid: false, Errors: []string{err.Error()}}, nil
	}
	merged := mergeDefaults(def, input)
	schema, err := compile(def)
	if err != nil {
		return PlanResult{}, err
	}
	if err := schema.Validate(merged); err != nil {
		return PlanResult{Valid: false, Errors: []string{err.Error()}}, nil
	}
	// Secret fields are write-only: strip before exposing value.
	clean, _ := json.Marshal(stripSecrets(def, merged))
	cur, err := s.Get(ctx, section)
	if err != nil {
		return PlanResult{}, err
	}
	changed := !bytes.Equal(cur.Value, clean)
	return PlanResult{Valid: true, Value: clean, Changed: changed}, nil
}

func (s *Service) Apply(ctx context.Context, section Section, raw json.RawMessage, expectVersion int64, actor string) (domain.Setting, error) {
	def, ok := Find(section)
	if !ok {
		return domain.Setting{}, ErrUnknownSection
	}
	cur, err := s.Get(ctx, section)
	if err != nil {
		return domain.Setting{}, err
	}
	if cur.Version != expectVersion {
		return domain.Setting{}, ErrVersionConflict
	}
	input, err := decodeMap(raw)
	if err != nil {
		return domain.Setting{}, err
	}
	merged := mergeDefaults(def, input)
	schema, err := compile(def)
	if err != nil {
		return domain.Setting{}, err
	}
	if err := schema.Validate(merged); err != nil {
		return domain.Setting{}, err
	}
	stored := map[string]any{}
	secretWrites := map[string]string{}
	for k, v := range merged {
		if def.SecretFields[k] {
			text, _ := v.(string)
			if text == "" {
				continue
			}
			if s.secrets == nil {
				return domain.Setting{}, errors.New("secret service unavailable")
			}
			ref := "secret://settings/" + string(section) + "/" + k
			stored[k] = ref
			secretWrites[ref] = text
			continue
		}
		stored[k] = v
	}
	// Write secrets before committing the Setting JSON path so a failed secret
	// write never leaves a dangling secret:// reference in the stored setting.
	if err := s.writeSecretValues(ctx, section, secretWrites); err != nil {
		return domain.Setting{}, err
	}
	rawStored, _ := json.Marshal(stored)
	set := domain.Setting{Section: string(section), Value: rawStored, UpdatedBy: actor}
	// Never destructively roll back the secret values on a failed JSON commit:
	// a losing concurrent writer must not delete a ref/value a winner committed
	// against. A stale write leaves an orphaned (encrypted, unreferenced) secret
	// value that is harmless and overwritten by the next successful Apply.
	if err := s.store.UpdateSettingIfVersion(ctx, set, expectVersion); err != nil {
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			return domain.Setting{}, ErrVersionConflict
		}
		return domain.Setting{}, err
	}
	out, err := s.Get(ctx, section)
	if err != nil {
		return domain.Setting{}, err
	}
	_ = strings.TrimSpace
	return out, nil
}

// writeSecretValues persists every new secret value before the setting JSON is
// committed. A failure here leaves the previous setting untouched (no dangling
// reference).
func (s *Service) writeSecretValues(ctx context.Context, section Section, secretWrites map[string]string) error {
	for ref, text := range secretWrites {
		if _, err := s.secrets.Put(ctx, "", "settings/"+string(section), ref, []byte(text)); err != nil {
			if errors.Is(err, store.ErrConflict) {
				if _, rerr := s.secrets.Rotate(ctx, "", ref, []byte(text)); rerr != nil {
					return rerr
				}
			} else {
				return err
			}
		}
	}
	return nil
}

// Reset returns the section to its defaults, incrementing the version and
// clearing any stored secret fields. When ifMatch is non-nil the current
// version must equal *ifMatch, otherwise ErrVersionConflict is returned.
func (s *Service) Reset(ctx context.Context, section Section, ifMatch *int64, actor string) (domain.Setting, error) {
	def, ok := Find(section)
	if !ok {
		return domain.Setting{}, ErrUnknownSection
	}
	cur, err := s.Get(ctx, section)
	if err != nil {
		return domain.Setting{}, err
	}
	if ifMatch != nil && cur.Version != *ifMatch {
		return domain.Setting{}, ErrVersionConflict
	}
	stored := map[string]any{}
	if d, err := decodeMap(def.Defaults); err == nil {
		for k, v := range d {
			if def.SecretFields[k] {
				continue
			}
			stored[k] = v
		}
	}
	rawStored, _ := json.Marshal(stored)
	set := domain.Setting{Section: string(section), Value: rawStored, UpdatedBy: actor}
	if err := s.store.UpdateSettingIfVersion(ctx, set, cur.Version); err != nil {
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			return domain.Setting{}, ErrVersionConflict
		}
		return domain.Setting{}, err
	}
	if s.secrets != nil {
		for field := range def.SecretFields {
			_ = s.secrets.Delete(ctx, "", "secret://settings/"+string(section)+"/"+field)
		}
	}
	return s.Get(ctx, section)
}

// ResolveSecret returns the plaintext value of a write-only setting field for
// server-side consumers (e.g. OIDC client credentials). It never appears in Get/Plan.
func (s *Service) ResolveSecret(ctx context.Context, section Section, field string) (string, error) {
	def, ok := Find(section)
	if !ok {
		return "", ErrUnknownSection
	}
	if !def.SecretFields[field] {
		return "", errors.New("champ non secret")
	}
	raw, err := s.store.GetSetting(ctx, string(section))
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	val, err := decodeMap(raw.Value)
	if err != nil {
		return "", err
	}
	ref, _ := val[field].(string)
	if ref == "" {
		return "", nil
	}
	if s.secrets == nil {
		return "", errors.New("service secrets indisponible")
	}
	plain, err := s.secrets.Reveal(ctx, "", ref)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
