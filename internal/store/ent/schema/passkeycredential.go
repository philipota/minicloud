package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// PasskeyCredential defines a WebAuthn/passkey credential enrolled by a principal.
type PasskeyCredential struct{ ent.Schema }

func (PasskeyCredential) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "passkey_credentials"}}
}

func (PasskeyCredential) Fields() []ent.Field {
	return []ent.Field{
		field.String("credential_id").MaxLen(255).Unique(),
		field.String("principal_uid").MaxLen(64),
		field.String("name").MaxLen(120).Default(""),
		field.Text("credential_json"),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}
