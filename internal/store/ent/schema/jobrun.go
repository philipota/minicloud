package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// JobRun records one execution attempt of a background job.
type JobRun struct{ ent.Schema }

func (JobRun) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "job_runs"}}
}

func (JobRun) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("job_name").MaxLen(64),
		field.String("tenant_uid").MaxLen(64).Default(""),
		field.String("scope_key").MaxLen(128),
		field.String("trigger").MaxLen(16),
		field.String("status").MaxLen(16).Default("queued"),
		field.Int("attempt").Default(1),
		field.String("cursor_before").MaxLen(512).Default(""),
		field.String("cursor_after").MaxLen(512).Default(""),
		field.Int("processed").Default(0),
		field.Int("succeeded").Default(0),
		field.Int("failed").Default(0),
		field.Int("skipped").Default(0),
		field.String("error").MaxLen(1024).Default(""),
		field.Time("started_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (JobRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("job_name", "scope_key", "created_at"),
		index.Fields("tenant_uid", "created_at"),
		index.Fields("status", "created_at"),
	}
}
