package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ResourceGroup defines the resource_groups entity.
type ResourceGroup struct{ ent.Schema }

func (ResourceGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "resource_groups"}}
}

func (ResourceGroup) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("project_uid"),
		field.String("name"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (ResourceGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("project_uid", "name").Unique(),
	}
}
