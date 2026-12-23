package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// CredentialLease defines a short-lived database credential lease. The
// plaintext credential is never stored in this table; SecretRef points to the
// encrypted secret entry managed by the credential broker.
type CredentialLease struct{ ent.Schema }

func (CredentialLease) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "credential_leases"}}
}

func (CredentialLease) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("resource_uid").MaxLen(64),
		field.String("username").MaxLen(128),
		field.Time("expires_at"),
		field.String("secret_ref").MaxLen(255),
		field.String("status").MaxLen(32).Default("active"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (CredentialLease) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("resource_uid", "username", "status").Unique(),
		index.Fields("expires_at"),
	}
}
