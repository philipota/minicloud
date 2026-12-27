package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// JobDefinition tracks the persistent schedule and runtime cursor of a
// background job for a given scope.
type JobDefinition struct{ ent.Schema }

func (JobDefinition) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "job_definitions"}}
}

func (JobDefinition) Fields() []ent.Field {
	return []ent.Field{
		field.String("job_name").MaxLen(64),
		field.String("tenant_uid").MaxLen(64).Default(""),
		field.String("scope_key").MaxLen(128),
		field.Int("interval_seconds").Default(30),
		field.Int("batch_size").Default(100),
		field.Bool("enabled").Default(true),
		field.String("cursor").MaxLen(512).Default(""),
		field.String("status").MaxLen(32).Default("pending"),
		field.String("last_error").MaxLen(1024).Default(""),
		field.Int("failure_count").Default(0),
		field.Time("next_run_at"),
		field.Time("last_run_at").Optional().Nillable(),
		field.Time("last_succeeded_at").Optional().Nillable(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (JobDefinition) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("job_name", "scope_key").Unique(),
		index.Fields("tenant_uid", "job_name"),
		index.Fields("enabled", "next_run_at"),
	}
}
