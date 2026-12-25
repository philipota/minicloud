package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RoleDefinition defines the role_definitions entity.
type RoleDefinition struct{ ent.Schema }

func (RoleDefinition) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "role_definitions"}}
}

func (RoleDefinition) Fields() []ent.Field {
	return []ent.Field{
		// tenant_uid="" identifies legacy custom roles created before tenant
		// scoping. They remain readable as a fallback for existing data.
		field.String("tenant_uid").MaxLen(64).Default(""),
		field.String("name").MaxLen(128),
		field.JSON("permissions", []string{}).Optional(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (RoleDefinition) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "name").Unique(),
	}
}
