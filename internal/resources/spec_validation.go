package resources

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"

	"github.com/philipota/minicloud/internal/catalog"
)

type cachedSpecSchema struct {
	raw    string
	schema *jsonschema.Schema
	err    error
}

var (
	specSchemaMu    sync.Mutex
	specSchemaCache = map[string]cachedSpecSchema{}
)

// ValidateSpec compiles the catalog SpecSchema (cached by provider/kind) and
// validates that spec is a JSON object matching it. Resource types without a
// schema skip schema validation for backward compatibility with legacy
// contracts, but literal secret values are rejected for every type.
func ValidateSpec(rt catalog.ResourceType, spec json.RawMessage) error {
	rawSpec := bytes.TrimSpace(spec)
	if len(rawSpec) == 0 {
		rawSpec = []byte("{}")
	}
	var value any
	if err := json.Unmarshal(rawSpec, &value); err != nil {
		return fmt.Errorf("spec JSON invalide: %w", err)
	}
	if _, ok := value.(map[string]any); !ok {
		return errors.New("spec doit être un objet JSON")
	}
	// New literal secret values are rejected at plan time (Create/Update); they
	// must enter through the KeyVault put-secret action and be referenced.
	if err := RejectLiteralSecretValues(spec); err != nil {
		return err
	}
	rawSchema := bytes.TrimSpace(rt.SpecSchema)
	if len(rawSchema) == 0 || bytes.Equal(rawSchema, []byte("null")) {
		return nil
	}
	key := rt.Provider + "/" + rt.Kind
	schema, err := loadSpecSchema(key, string(rawSchema))
	if err != nil {
		return fmt.Errorf("spec schema invalide pour %s: %w", key, err)
	}
	if err := schema.Validate(value); err != nil {
		return fmt.Errorf("spec invalide pour %s: %w", key, err)
	}
	return nil
}

func loadSpecSchema(key, raw string) (*jsonschema.Schema, error) {
	specSchemaMu.Lock()
	defer specSchemaMu.Unlock()
	if cached, ok := specSchemaCache[key]; ok && cached.raw == raw {
		return cached.schema, cached.err
	}
	compiler := jsonschema.NewCompiler()
	cached := cachedSpecSchema{raw: raw}
	if err := compiler.AddResource("spec.json", bytes.NewReader([]byte(raw))); err != nil {
		cached.err = err
	} else {
		cached.schema, cached.err = compiler.Compile("spec.json")
	}
	specSchemaCache[key] = cached
	return cached.schema, cached.err
}
