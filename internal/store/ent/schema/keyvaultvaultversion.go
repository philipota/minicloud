package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultVaultVersion defines the non-secret history of a vault's metadata
// revisions (for compatibility with /vault/sets/{uid}/versions). It never
// contains secret values or ciphertext.
type KeyVaultVaultVersion struct{ ent.Schema }

func (KeyVaultVaultVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_vault_versions"}}
}

func (KeyVaultVaultVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64),
		field.String("tenant_uid").MaxLen(64),
		field.String("vault_uid").MaxLen(64),
		field.Int("version"),
		field.String("reason").MaxLen(128).Default(""),
		field.String("name").MaxLen(128),
		field.Int("key_version").Default(1),
		field.String("key_fingerprint").MaxLen(128).Default(""),
		field.Int("entry_count").Default(0),
		field.String("created_by").MaxLen(64).Default(""),
		field.Time("created_at"),
	}
}

func (KeyVaultVaultVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "uid").Unique(),
		index.Fields("tenant_uid", "vault_uid", "version").Unique(),
		index.Fields("tenant_uid", "vault_uid"),
	}
}
