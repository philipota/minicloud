package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// OAuthRefreshToken defines the oauth_refresh_tokens entity.
type OAuthRefreshToken struct{ ent.Schema }

func (OAuthRefreshToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "oauth_refresh_tokens"}}
}

func (OAuthRefreshToken) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").MaxLen(128).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("principal_uid").MaxLen(64),
		field.String("client_id").MaxLen(64),
		field.JSON("scopes", []string{}).Optional(),
		field.Time("expires_at"),
		field.Time("revoked_at").Optional().Nillable(),
		field.Time("created_at"),
	}
}
