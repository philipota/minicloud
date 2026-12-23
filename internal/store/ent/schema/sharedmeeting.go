package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SharedMeeting records a MiniCloud Meet room owned by an active tenant user.
type SharedMeeting struct{ ent.Schema }

func (SharedMeeting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "shared_meetings"}}
}

func (SharedMeeting) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("owner_principal_uid").MaxLen(64),
		field.String("room").MaxLen(128),
		field.String("title").MaxLen(255),
		field.Bool("lobby").Default(true),
		field.String("password_hash").MaxLen(128).Default(""),
		field.Time("expires_at"),
		field.Time("created_at"),
	}
}

func (SharedMeeting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "room").Unique(),
		index.Fields("tenant_uid", "expires_at"),
	}
}
