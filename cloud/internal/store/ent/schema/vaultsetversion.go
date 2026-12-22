package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// VaultSetVersion defines the vault_set_versions entity.
type VaultSetVersion struct{ ent.Schema }

func (VaultSetVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "vault_set_versions"}}
}

func (VaultSetVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("tenant_uid"),
		field.String("vault_set_uid"),
		field.Int("version"),
		field.String("reason").Default(""),
		field.String("name"),
		field.Int("key_version"),
		field.String("key_fingerprint"),
		field.Int("entry_count").Default(0),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.String("created_by").Default(""),
		field.Time("created_at"),
	}
}

func (VaultSetVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("vault_set_uid", "version").Unique(),
	}
}
