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
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("vault_set_uid").MaxLen(64),
		field.Int("version"),
		field.String("reason").MaxLen(128).Default(""),
		field.String("name").MaxLen(128),
		field.Int("key_version"),
		field.String("key_fingerprint").MaxLen(128),
		field.Int("entry_count").Default(0),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.String("created_by").MaxLen(64).Default(""),
		field.Time("created_at"),
	}
}

func (VaultSetVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("vault_set_uid", "version").Unique(),
	}
}
