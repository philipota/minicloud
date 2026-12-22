package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type LeaderLease struct{ ent.Schema }

func (LeaderLease) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "leader_leases"}}
}

func (LeaderLease) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(64).Unique(),
		field.String("holder").MaxLen(128),
		field.Time("expires_at"),
		field.Time("updated_at"),
	}
}

func (LeaderLease) Indexes() []ent.Index {
	return []ent.Index{index.Fields("expires_at")}
}
