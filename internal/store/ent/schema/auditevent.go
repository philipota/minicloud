package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AuditEvent defines the audit_events entity.
type AuditEvent struct{ ent.Schema }

func (AuditEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "audit_events"}}
}

func (AuditEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64).Default(""),
		field.String("project_uid").MaxLen(64).Default(""),
		field.String("actor_uid").MaxLen(64).Default(""),
		field.String("action").MaxLen(128),
		field.String("target_uid").MaxLen(64).Default(""),
		field.String("target_kind").MaxLen(32).Default(""),
		field.String("result").MaxLen(32),
		field.String("request_id").MaxLen(64).Default(""),
		field.String("source_ip").MaxLen(64).Default(""),
		field.JSON("details", map[string]any{}).Optional(),
		field.Time("created_at"),
	}
}

func (AuditEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "project_uid", "created_at"),
	}
}
