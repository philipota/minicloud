package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ResourceBackup defines the resource_backups entity.
type ResourceBackup struct{ ent.Schema }

func (ResourceBackup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "resource_backups"}}
}

func (ResourceBackup) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("project_uid").MaxLen(64),
		field.String("resource_uid").MaxLen(64),
		field.String("operation_uid").MaxLen(64).Unique(),
		field.String("path").MaxLen(1024),
		field.Int64("size_bytes").Default(0),
		field.Time("created_at"),
	}
}

func (ResourceBackup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("resource_uid"),
	}
}
