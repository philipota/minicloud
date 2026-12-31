package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultVault defines the unified Key Vault registry. Every vault (a
// security/keyvault resource, a platform vault derived from a legacy
// /vault/sets entry, or an internal vault backing resource/platform secrets)
// has exactly one non-secret metadata row here.
type KeyVaultVault struct{ ent.Schema }

func (KeyVaultVault) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_vaults"}}
}

func (KeyVaultVault) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("kind").MaxLen(32).Default("resource"),
		field.String("source").MaxLen(128).Default(""),
		field.String("base_url").MaxLen(512).Default(""),
		field.Int("version").Default(1),
		field.Int("key_version").Default(1),
		field.String("key_fingerprint").MaxLen(128).Default(""),
		field.String("created_by").MaxLen(64).Default(""),
		field.String("updated_by").MaxLen(64).Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (KeyVaultVault) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "uid"),
		index.Fields("tenant_uid", "name"),
		index.Fields("tenant_uid", "kind", "updated_at"),
	}
}
