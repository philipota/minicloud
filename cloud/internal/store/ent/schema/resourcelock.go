package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ResourceLock defines the resource_locks entity.
type ResourceLock struct{ ent.Schema }

func (ResourceLock) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "resource_locks"}}
}

func (ResourceLock) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("scope_type"),
		field.String("scope_uid"),
		field.String("name"),
		field.String("kind"),
		field.String("created_by").Default(""),
		field.Time("created_at"),
	}
}

func (ResourceLock) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("scope_type", "scope_uid", "name").Unique(),
	}
}
