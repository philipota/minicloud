package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ResourceIdentityAssignment links a resource to user-assigned managed identities.
type ResourceIdentityAssignment struct{ ent.Schema }

func (ResourceIdentityAssignment) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "resource_identity_assignments"}}
}

func (ResourceIdentityAssignment) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid").MaxLen(64),
		field.String("resource_uid").MaxLen(64),
		field.String("identity_principal_uid").MaxLen(64),
		field.Time("created_at"),
	}
}

func (ResourceIdentityAssignment) Indexes() []ent.Index {
	return []ent.Index{index.Fields("resource_uid", "identity_principal_uid").Unique()}
}
