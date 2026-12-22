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
		field.String("uid").Unique(),
		field.String("resource_id").Unique(),
		field.String("name"),
		field.String("provider"),
		field.String("type"),
		field.String("api_version"),
		field.String("tenant_uid"),
		field.String("project_uid"),
		field.String("group_uid"),
		field.String("tenant_name"),
		field.String("project_name"),
		field.String("group_name"),
		field.String("location"),
		field.String("plan"),
		field.JSON("tags", map[string]string{}).Optional(),
		field.JSON("spec", json.RawMessage{}).Optional(),
		field.Int64("generation").Default(1),
		field.JSON("status", domain.ResourceStatus{}).Optional(),
		field.JSON("outputs", map[string]any{}).Optional(),
		field.JSON("secret_refs", map[string]string{}).Optional(),
		field.String("etag").Default("1"),
		field.String("subscription_uid").Default(""),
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
