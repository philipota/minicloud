package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Subscription defines the subscriptions entity.
type Subscription struct{ ent.Schema }

func (Subscription) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "subscriptions"}}
}

func (Subscription) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("tenant_uid"),
		field.String("name"),
		field.String("plan").Default("standard"),
		field.String("state").Default("Active"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (Subscription) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "name").Unique(),
	}
}
