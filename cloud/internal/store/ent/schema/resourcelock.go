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
		field.String("uid").MaxLen(64).Unique(),
		field.String("scope_type").MaxLen(32),
		field.String("scope_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("kind").MaxLen(32),
		field.String("created_by").MaxLen(64).Default(""),
		field.Time("created_at"),
	}
}

func (ResourceLock) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("scope_type", "scope_uid", "name").Unique(),
	}
}
