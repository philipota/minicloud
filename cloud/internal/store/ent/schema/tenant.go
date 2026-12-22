package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// Tenant defines the tenants entity.
type Tenant struct{ ent.Schema }

func (Tenant) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "tenants"}}
}

func (Tenant) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("name").Unique(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}
