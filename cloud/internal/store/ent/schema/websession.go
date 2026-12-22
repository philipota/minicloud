package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type WebSession struct{ ent.Schema }

func (WebSession) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "web_sessions"}}
}

func (WebSession) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").MaxLen(128).Unique(),
		field.Bytes("principal_payload"),
		field.String("csrf_token").MaxLen(128),
		field.String("security_stamp").MaxLen(128).Default(""),
		field.Time("expires_at"),
		field.Time("last_seen"),
		field.Time("created_at"),
	}
}

func (WebSession) Indexes() []ent.Index {
	return []ent.Index{index.Fields("expires_at")}
}
