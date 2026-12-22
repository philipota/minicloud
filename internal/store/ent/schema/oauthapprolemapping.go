package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OAuthAppRoleMapping defines the oauth_app_role_mappings entity.
type OAuthAppRoleMapping struct{ ent.Schema }

func (OAuthAppRoleMapping) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "oauth_app_role_mappings"}}
}

func (OAuthAppRoleMapping) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid").MaxLen(64),
		field.String("client_id").MaxLen(64),
		field.String("group_name").MaxLen(128),
		field.String("role").MaxLen(128),
		field.Time("created_at"),
	}
}

func (OAuthAppRoleMapping) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "client_id", "group_name", "role").Unique(),
	}
}
