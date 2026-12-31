package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OAuthClient defines the oauth_clients entity.
type OAuthClient struct{ ent.Schema }

func (OAuthClient) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "oauth_clients"}}
}

func (OAuthClient) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid").MaxLen(64),
		field.String("client_id").MaxLen(64),
		field.String("name").MaxLen(128),
		field.Bool("public").Default(false),
		field.String("principal_uid").MaxLen(64).Default(""),
		field.String("secret_hash").MaxLen(128).Default(""),
		field.Text("client_certificate").Default(""),
		field.JSON("redirect_uris", []string{}).Optional(),
		field.JSON("scopes", []string{}).Optional(),
		field.Bool("trusted").Default(false),
		field.String("required_permission").MaxLen(128).Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (OAuthClient) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "client_id").Unique(),
		index.Fields("tenant_uid", "name").Unique(),
	}
}
