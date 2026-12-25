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
		field.String("uid").MaxLen(64).Unique(),
		field.String("kind").MaxLen(32),
		field.String("tenant_uid").MaxLen(64),
		field.String("subject").MaxLen(191).Default(""),
		field.String("external_issuer").MaxLen(512).Default(""),
		field.String("external_subject").MaxLen(191).Default(""),
		field.String("external_identity_key").MaxLen(64).Optional().Nillable().Unique(),
		field.String("email").MaxLen(320).Default(""),
		field.String("name").MaxLen(128).Default(""),
		field.JSON("groups", []string{}).Optional(),
		field.String("secret_hash").MaxLen(128).Default(""),
		field.String("security_stamp").MaxLen(128).Default(""),
		field.Bool("disabled").Default(false),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (Principal) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "kind", "subject"),
		index.Fields("tenant_uid", "kind", "external_issuer", "external_subject"),
		index.Fields("tenant_uid", "kind", "name"),
	}
}
