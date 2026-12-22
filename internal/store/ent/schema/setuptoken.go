package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type SetupToken struct{ ent.Schema }

func (SetupToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "setup_tokens"}}
}

func (SetupToken) Fields() []ent.Field {
	return []ent.Field{
		field.String("slot").MaxLen(32).Unique(),
		field.String("token_hash").MaxLen(128).Unique(),
		field.Time("consumed_at").Optional().Nillable(),
		field.Time("created_at"),
	}
}
