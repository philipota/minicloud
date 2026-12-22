package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OAuthConsent defines the oauth_consents entity.
type OAuthConsent struct{ ent.Schema }

func (OAuthConsent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "oauth_consents"}}
}

func (OAuthConsent) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid").MaxLen(64),
		field.String("principal_uid").MaxLen(64),
		field.String("client_id").MaxLen(64),
		field.JSON("scopes", []string{}).Optional(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (OAuthConsent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "principal_uid", "client_id").Unique(),
	}
}
