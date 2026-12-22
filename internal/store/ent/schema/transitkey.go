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
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("type").MaxLen(64),
		field.Bool("derived").Default(false),
		field.Bool("convergent").Default(false),
		field.Int("latest_version").Default(1),
		field.Int("min_encryption_version").Default(1),
		field.String("created_by").MaxLen(64).Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (TransitKey) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "name").Unique(),
	}
}
