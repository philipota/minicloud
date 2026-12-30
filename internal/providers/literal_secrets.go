package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
)

// literalSecretKeys are the provider-spec JSON keys that carry a literal secret
// value. A provider spec must never embed a secret value: secrets enter through
// the KeyVault `put-secret` action and are referenced by name. Any other field
// carrying a secret must use a *Secret name reference instead.
var literalSecretKeys = map[string]bool{
	"value":       true,
	"secretValue": true,
}

type literalSecretField struct {
	path  string // JSON path, e.g. "secrets[0].value"
	value string
}

func isLiteralSecretKey(key string) bool {
	return literalSecretKeys[key]
}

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
			for key, val := range v {
				child := path + "." + key
				if isLiteralSecretKey(key) {
					if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
						fields = append(fields, literalSecretField{path: child, value: s})
					}
				}
				walk(val, child)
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

// rejectLiteralSecretValues rejects a provider spec that embeds a literal
// secret value. The error names only the offending field, never the value.
func rejectLiteralSecretValues(spec json.RawMessage) error {
	fields, err := scanLiteralSecretFields(spec)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		return fmt.Errorf("spec: valeur de secret littérale interdite dans %q; utiliser l'action put-secret et une référence de secret", fields[0].path)
	}
	return nil
}

// literalSecretName derives a deterministic KeyVault secret name from a JSON
// field path so a migrated literal value can be re-referenced.
func literalSecretName(path string) string {
	cleaned := strings.ToLower(strings.TrimSpace(path))
	var b strings.Builder
	for _, r := range cleaned {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = "literal"
	}
	return name
}

// scrubLiteralSecretFields removes every literal secret field from the decoded
// spec tree in place.
func scrubLiteralSecretFields(root any) {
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
}

// migrateLiteralSecretValues performs the one-time legacy migration of
// persisted provider specs: every literal secret value is imported into the
// canonical KeyVault and removed from the spec. It returns the scrubbed spec
// and the imported references. On failure it returns only the field name —
// never the secret value.
func migrateLiteralSecretValues(ctx context.Context, sec *secrets.Service, r domain.Resource) (json.RawMessage, map[string]string, error) {
	if sec == nil || len(r.Spec) == 0 {
		return r.Spec, nil, nil
	}
	fields, err := scanLiteralSecretFields(r.Spec)
	if err != nil {
		return nil, nil, err
	}
	if len(fields) == 0 {
		return r.Spec, nil, nil
	}
	var root any
	if err := json.Unmarshal(r.Spec, &root); err != nil {
		return nil, nil, err
	}
	refs := map[string]string{}
	scrubLiteralSecretFields(root)
	for _, f := range fields {
		name := literalSecretName(f.path)
		ref := "secret://" + r.UID + "/" + name
		if _, err := sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(f.value)); err != nil {
			return nil, nil, fmt.Errorf("spec: impossible d'importer le secret littéral %q dans KeyVault", f.path)
		}
		refs[name] = ref
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, nil, err
	}
	return raw, refs, nil
}
