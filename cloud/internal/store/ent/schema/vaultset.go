package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// VaultSet defines the vault_sets entity.
type VaultSet struct{ ent.Schema }

func (VaultSet) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "vault_sets"}}
}

func (VaultSet) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("tenant_uid"),
		field.String("name"),
		field.Int("key_version").Default(1),
		field.String("key_fingerprint"),
		field.Int("version").Default(1),
		field.Int("entry_count").Default(0),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.String("created_by").Default(""),
		field.String("updated_by").Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (VaultSet) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "updated_at"),
	}
}
