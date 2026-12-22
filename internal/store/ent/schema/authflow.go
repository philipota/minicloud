package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type AuthFlow struct{ ent.Schema }

func (AuthFlow) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "auth_flows"}}
}

func (AuthFlow) Fields() []ent.Field {
	return []ent.Field{
		field.String("flow_key").MaxLen(128).Unique(),
		field.String("kind").MaxLen(32),
		field.Bytes("payload"),
		field.Time("expires_at"),
		field.Int("attempts").Default(0),
		field.Time("created_at"),
	}
}

func (AuthFlow) Indexes() []ent.Index {
	return []ent.Index{index.Fields("kind", "expires_at")}
}
