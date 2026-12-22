package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// GroupMember defines the group_members entity.
type GroupMember struct{ ent.Schema }

func (GroupMember) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "group_members"}}
}

func (GroupMember) Fields() []ent.Field {
	return []ent.Field{
		field.String("group_uid").MaxLen(64),
		field.String("principal_uid").MaxLen(64),
		field.Time("created_at"),
	}
}

func (GroupMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_uid", "principal_uid").Unique(),
		index.Fields("principal_uid"),
	}
}
