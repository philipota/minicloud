package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// FederatedIdentityCredential defines the federated_identity_credentials entity.
type FederatedIdentityCredential struct{ ent.Schema }

func (FederatedIdentityCredential) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "federated_identity_credentials"}}
}

func (FederatedIdentityCredential) Fields() []ent.Field {
	return []ent.Field{
		field.String("identity_principal_uid").MaxLen(64),
		field.String("tenant_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("issuer"),
		field.String("subject"),
		field.JSON("audiences", []string{}),
		field.Time("created_at"),
	}
}

func (FederatedIdentityCredential) Indexes() []ent.Index {
	return []ent.Index{index.Fields("identity_principal_uid", "name").Unique()}
}
