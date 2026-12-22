package schema

import (
	"encoding/json"

	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

// Resource defines the resources entity.
type Resource struct{ ent.Schema }

func (Resource) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "resources"}}
}

func (Resource) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("resource_id").MaxLen(512).Unique(),
		field.String("name").MaxLen(128),
		field.String("provider").MaxLen(64),
		field.String("type").MaxLen(64),
		field.String("api_version").MaxLen(32),
		field.String("tenant_uid").MaxLen(64),
		field.String("project_uid").MaxLen(64),
		field.String("group_uid").MaxLen(64),
		field.String("tenant_name").MaxLen(128),
		field.String("project_name").MaxLen(128),
		field.String("group_name").MaxLen(128),
		field.String("location").MaxLen(128),
		field.String("plan").MaxLen(64),
		field.JSON("tags", map[string]string{}).Optional(),
		field.JSON("spec", json.RawMessage{}).Optional(),
		field.Int64("generation").Default(1),
		field.JSON("status", domain.ResourceStatus{}).Optional(),
		field.JSON("outputs", map[string]any{}).Optional(),
		field.JSON("secret_refs", map[string]string{}).Optional(),
		field.String("etag").MaxLen(64).Default("1"),
		field.String("subscription_uid").MaxLen(64).Default(""),
		field.String("subscription_name").Default(""),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (Resource) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "project_uid", "group_uid", "provider", "type", "name").Unique(),
	}
}
