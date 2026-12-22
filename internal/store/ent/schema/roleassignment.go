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
		field.String("uid").MaxLen(64).Unique(),
		field.String("principal_uid").MaxLen(64),
		field.String("role").MaxLen(128),
		field.String("scope_type").MaxLen(32),
		field.String("scope_uid").MaxLen(64),
		field.String("tenant_uid").MaxLen(64).Default(""),
	}
}

func (RoleAssignment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("principal_uid", "role", "scope_type", "scope_uid").Unique(),
	}
}
