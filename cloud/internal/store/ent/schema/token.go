package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// Token defines the tokens entity.
type Token struct{ ent.Schema }

func (Token) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "tokens"}}
}

func (Token) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").Unique(),
		field.String("principal_uid"),
		field.String("token_hash").Unique(),
		field.String("name").Default(""),
		field.String("client_id").Default(""),
		field.JSON("scopes", []string{}).Optional(),
		field.Time("expires_at"),
		field.Time("revoked_at").Optional().Nillable(),
		field.Time("last_used_at").Optional().Nillable(),
		field.Time("created_at"),
	}
}
