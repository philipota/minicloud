package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OAuthAppRole defines the oauth_app_roles entity.
type OAuthAppRole struct{ ent.Schema }

func (OAuthAppRole) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "oauth_app_roles"}}
}

func (OAuthAppRole) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid"),
		field.String("client_id"),
		field.String("role"),
		field.String("description").Default(""),
		field.Time("created_at"),
	}
}

func (OAuthAppRole) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "client_id", "role").Unique(),
	}
}
