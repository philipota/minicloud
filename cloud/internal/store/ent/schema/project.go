package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Project defines the projects entity.
type Project struct{ ent.Schema }

func (Project) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "projects"}}
}

func (Project) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("tenant_uid"),
		field.String("subscription_uid").Default(""),
		field.String("subscription_name").Default(""),
		field.String("name"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (Project) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "name").Unique(),
	}
}
