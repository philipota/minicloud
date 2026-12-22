package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RoleAssignment defines the role_assignments entity.
type RoleAssignment struct{ ent.Schema }

func (RoleAssignment) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "role_assignments"}}
}

func (RoleAssignment) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("principal_uid"),
		field.String("role"),
		field.String("scope_type"),
		field.String("scope_uid"),
		field.String("tenant_uid").Default(""),
	}
}

func (RoleAssignment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("principal_uid", "role", "scope_type", "scope_uid").Unique(),
	}
}
