package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Operation defines the operations entity.
type Operation struct{ ent.Schema }

func (Operation) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "operations"}}
}

func (Operation) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("target_uid").MaxLen(64).Default(""),
		field.String("target_kind").MaxLen(32).Default(""),
		field.String("target_id").Default(""),
		field.String("project_uid").MaxLen(64).Default(""),
		field.String("kind").MaxLen(32),
		field.String("status"),
		field.Int64("target_generation").Default(0),
		field.Int("progress").Default(0),
		field.String("error").Default(""),
		field.String("actor").Default(""),
		field.String("request_id").MaxLen(64).Default(""),
		field.String("idempotency_key").MaxLen(128).Default(""),
		field.String("lease_owner").MaxLen(128).Default(""),
		field.Time("lease_expires_at").Optional().Nillable(),
		field.Time("started_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
		field.Time("created_at"),
	}
}

func (Operation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("actor", "target_uid", "kind", "idempotency_key"),
	}
}
