package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Secret defines the secrets entity.
type Secret struct{ ent.Schema }

func (Secret) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "secrets"}}
}

func (Secret) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("scope_uid").MaxLen(64).Default(""),
		field.String("ref").MaxLen(255),
		field.Int("version").Default(1),
		field.String("key_id").MaxLen(64).Default(""),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.Time("created_at"),
	}
}

func (Secret) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "ref").Unique(),
	}
}
