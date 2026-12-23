package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SharedServiceAccount tracks automatic provisioning of a platform user into
// a shared service (MiniCloud Chat, Meet, Drive).
type SharedServiceAccount struct{ ent.Schema }

func (SharedServiceAccount) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "shared_service_accounts"}}
}

func (SharedServiceAccount) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("principal_uid").MaxLen(64),
		field.String("service_id").MaxLen(32),
		field.String("external_id").MaxLen(255),
		field.String("status").MaxLen(32).Default("Pending"),
		field.String("last_error").MaxLen(1024).Default(""),
		field.Time("last_synced_at").Optional().Nillable(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (SharedServiceAccount) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "principal_uid", "service_id").Unique(),
		index.Fields("tenant_uid", "service_id"),
		index.Fields("principal_uid"),
	}
}
