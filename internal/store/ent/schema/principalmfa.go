package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// PrincipalMFA defines the principal_mfa entity.
type PrincipalMFA struct{ ent.Schema }

func (PrincipalMFA) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "principal_mfa"}}
}

func (PrincipalMFA) Fields() []ent.Field {
	return []ent.Field{
		field.String("principal_uid").MaxLen(64).Unique(),
		field.String("totp_ref").MaxLen(255),
		field.Bool("confirmed").Default(false),
		field.JSON("recovery_hashes", []string{}).Optional(),
		field.Int64("last_used_step").Default(0),
		field.Int64("revision").Default(0),
		field.Time("expires_at").Optional(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}
