package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
)

// literalSecretKeys are the provider-spec JSON keys that carry a literal secret
// value. A provider spec must never embed a secret value: secrets enter through
// the KeyVault `put-secret` action and are referenced by name. Fields carrying
// a secret reference use a *Secret name reference instead.
var literalSecretKeys = map[string]bool{
	"value":       true,
	"secretValue": true,
}

// vaultSecretNameRE mirrors the KeyVault secret-name contract used by the
// canonical repository and the provider lookup path.
var vaultSecretNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)

type literalSecretField struct {
	path     string // JSON path, e.g. "$.secrets[0].value"
	value    string
	name     string // sibling "name" of the containing secret entry
	env      string // sibling "env"
	filePath string // sibling "path"
	mode     uint32 // sibling "mode"
}

func isLiteralSecretKey(key string) bool {
	return literalSecretKeys[key]
}

func stringField(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func uintField(m map[string]any, key string) uint32 {
	switch v := m[key].(type) {
	case float64:
		return uint32(v)
	case int:
		return uint32(v)
	case int64:
		return uint32(v)
	case json.Number:
		n, _ := v.Int64()
		return uint32(n)
	}
	return 0
}

// scanLiteralSecretFields walks a provider spec and returns every literal
// secret value together with the name/env/path of its containing secret entry.
// Field paths are stable and are the only identifiers used in error messages —
// never the secret value.
func scanLiteralSecretFields(spec json.RawMessage) ([]literalSecretField, error) {
	if len(spec) == 0 {
		return nil, nil
	}
	var root any
	if err := json.Unmarshal(spec, &root); err != nil {
		return nil, err
	}
	var fields []literalSecretField
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch v := node.(type) {
		case map[string]any:
			for _, key := range []string{"value", "secretValue"} {
				if s, ok := v[key].(string); ok && strings.TrimSpace(s) != "" {
					fields = append(fields, literalSecretField{
						path:     path + "." + key,
						value:    s,
						name:     stringField(v, "name"),
						env:      stringField(v, "env"),
						filePath: stringField(v, "path"),
						mode:     uintField(v, "mode"),
					})
				}
			}
			for key, val := range v {
				walk(val, path+"."+key)
			}
		case []any:
			for i, item := range v {
				walk(item, fmt.Sprintf("%s[%d]", path, i))
			}
		}
	}
	walk(root, "$")
	return fields, nil
}

// RejectLiteralSecretValues rejects a provider spec that embeds a literal
// secret value. The error names only the offending field, never the value.
func RejectLiteralSecretValues(spec json.RawMessage) error {
	fields, err := scanLiteralSecretFields(spec)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		return fmt.Errorf("spec: valeur de secret littérale interdite dans %q; utiliser l'action put-secret et une référence de secret", fields[0].path)
	}
	return nil
}

// scrubLiteralSecretFields returns a copy of spec with every literal secret
// field removed, leaving the surrounding entry (name/env/path) intact.
func scrubLiteralSecretFields(spec json.RawMessage) (json.RawMessage, error) {
	var root any
	if err := json.Unmarshal(spec, &root); err != nil {
		return nil, err
	}
	var walk func(node any)
	walk = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			for key := range v {
				if isLiteralSecretKey(key) {
					delete(v, key)
					continue
				}
				walk(v[key])
			}
		case []any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(root)
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// resolveMigrationVault returns the KeyVault resource that a legacy literal
// spec migrates into: the vault named by spec.vault, or the single KeyVault of
// the project when spec.vault is empty.
func (s *Service) resolveMigrationVault(ctx context.Context, r domain.Resource) (domain.Resource, error) {
	if s.store == nil {
		return domain.Resource{}, errors.New("store indisponible")
	}
	var spec struct {
		Vault string `json:"vault"`
	}
	_ = json.Unmarshal(r.Spec, &spec)
	list, err := s.store.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return domain.Resource{}, err
	}
	var matches []domain.Resource
	for _, x := range list {
		if x.Provider != "security" || x.Type != "keyvault" {
			continue
		}
		if spec.Vault == "" || x.Name == spec.Vault {
			matches = append(matches, x)
		}
	}
	if len(matches) == 0 {
		return domain.Resource{}, errors.New("KeyVault introuvable pour la migration des secrets littéraux")
	}
	if spec.Vault == "" && len(matches) > 1 {
		return domain.Resource{}, errors.New("plusieurs KeyVault dans le projet : préciser spec.vault")
	}
	return matches[0], nil
}

// migrateLiteralSecrets performs the one-time legacy migration of a persisted
// provider spec: every literal secret value is imported into the canonical
// KeyVault under its entry name, the vault resource's SecretRefs map is updated
// so the provider lookup consumes it, and the literal field is scrubbed from the
// spec (persisted without bumping the generation). It returns the updated
// resource and whether a migration happened. Failures name only the field —
// never the secret value — and the apply fails.
func (s *Service) migrateLiteralSecrets(ctx context.Context, r domain.Resource) (domain.Resource, bool, error) {
	if s.sec == nil || len(r.Spec) == 0 {
		return r, false, nil
	}
	fields, err := scanLiteralSecretFields(r.Spec)
	if err != nil {
		return r, false, err
	}
	if len(fields) == 0 {
		return r, false, nil
	}
	// Every literal secret must be migratable: a valid name plus an env or
	// path consumer. Any non-migratable entry fails the apply naming the field.
	for _, f := range fields {
		if !vaultSecretNameRE.MatchString(f.name) {
			return r, false, fmt.Errorf("spec: impossible de migrer le secret littéral %q: nom de secret manquant ou invalide", f.path)
		}
		if f.env == "" && f.filePath == "" {
			return r, false, fmt.Errorf("spec: impossible de migrer le secret littéral %q: env ou path requis", f.path)
		}
	}
	vault, err := s.resolveMigrationVault(ctx, r)
	if err != nil {
		return r, false, fmt.Errorf("spec: impossible de migrer le secret littéral %q: %w", fields[0].path, err)
	}
	repo := keyvault.NewDBRepository(s.store, s.sec)
	// The returned SecretBundle is discarded by the migration; only the central
	// secret row and the vault SecretRefs update matter. Use a neutral empty
	// base URL rather than a fake hostname so no bogus endpoint is ever emitted.
	baseURL := ""
	refs := map[string]string{}
	for k, v := range vault.SecretRefs {
		refs[k] = v
	}
	for _, f := range fields {
		value := f.value
		target := "secret://" + vault.UID + "/" + f.name
		// Idempotent retry: a prior partial attempt may already have imported
		// this entry and updated the vault's SecretRefs before failing on a later
		// step. Re-importing would create a duplicate KeyVault version; instead
		// keep the already-persisted ref and continue to the scrub.
		if refs[f.name] != target {
			if _, err := repo.PutSecretVersion(ctx, r.TenantUID, vault.UID, vault.Name, baseURL, f.name, keyvault.SecretSetParameters{Value: &value}); err != nil {
				return r, false, fmt.Errorf("spec: impossible d'importer le secret littéral %q dans KeyVault", f.path)
			}
		}
		refs[f.name] = target
	}
	// Persist the updated vault SecretRefs map atomically so provider lookup
	// resolves the imported secret.
	if _, err := s.store.UpdateResourceObserved(ctx, vault.UID, vault.Generation, vault.Status, vault.Outputs, refs); err != nil {
		return r, false, fmt.Errorf("spec: impossible d'enregistrer la référence KeyVault du secret littéral %q", fields[0].path)
	}
	// Scrub last: the literal value is only removed from the spec once the
	// import and the ref update have both succeeded, so a failure never loses
	// the literal before it is safely persisted in KeyVault.
	scrubbed, err := scrubLiteralSecretFields(r.Spec)
	if err != nil {
		return r, false, err
	}
	if err := s.store.UpdateResourceSpec(ctx, r.UID, scrubbed, r.Generation); err != nil {
		return r, false, err
	}
	r.Spec = scrubbed
	return r, true, nil
}
