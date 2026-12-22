package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// RoleDefinition defines the role_definitions entity.
type RoleDefinition struct{ ent.Schema }

func (RoleDefinition) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "role_definitions"}}
}

func (RoleDefinition) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(128).Unique(),
		field.JSON("permissions", []string{}).Optional(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}
