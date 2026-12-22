package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type ControlKey struct{ ent.Schema }

func (ControlKey) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "control_keys"}}
}

func (ControlKey) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(64).Unique(),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}
