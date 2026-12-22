package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Principal defines the principals entity.
type Principal struct{ ent.Schema }

func (Principal) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "principals"}}
}

func (Principal) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("kind"),
		field.String("tenant_uid"),
		field.String("subject").Default(""),
		field.String("email").Default(""),
		field.String("name").Default(""),
		field.JSON("groups", []string{}).Optional(),
		field.String("secret_hash").Default(""),
		field.String("security_stamp").Default(""),
		field.Bool("disabled").Default(false),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (Principal) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "kind", "subject"),
		index.Fields("tenant_uid", "kind", "name"),
	}
}
