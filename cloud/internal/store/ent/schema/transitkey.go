package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// TransitKey defines the transit_keys entity.
type TransitKey struct{ ent.Schema }

func (TransitKey) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "transit_keys"}}
}

func (TransitKey) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("tenant_uid"),
		field.String("name"),
		field.String("type"),
		field.Bool("derived").Default(false),
		field.Bool("convergent").Default(false),
		field.Int("latest_version").Default(1),
		field.Int("min_encryption_version").Default(1),
		field.String("created_by").Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (TransitKey) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "name").Unique(),
	}
}
