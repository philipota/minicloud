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
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.Int("key_version").Default(1),
		field.String("key_fingerprint").MaxLen(128),
		field.Int("version").Default(1),
		field.Int("entry_count").Default(0),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.String("created_by").MaxLen(64).Default(""),
		field.String("updated_by").MaxLen(64).Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (VaultSet) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "updated_at"),
	}
}
