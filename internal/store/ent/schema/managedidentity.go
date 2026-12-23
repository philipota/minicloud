package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// ManagedIdentity defines the managed_identities entity.
type ManagedIdentity struct{ ent.Schema }

func (ManagedIdentity) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "managed_identities"}}
}

func (ManagedIdentity) Fields() []ent.Field {
	return []ent.Field{
		field.String("principal_uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("resource_uid").MaxLen(64).Default(""),
		field.String("client_id").MaxLen(64).Unique(),
		field.String("key_hash"),
		field.String("identity_type").Default("SystemAssigned"),
		field.String("name").MaxLen(128).Default(""),
		field.Time("created_at"),
	}
}
