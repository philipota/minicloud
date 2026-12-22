package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// TransitKeyVersion defines the transit_key_versions entity.
type TransitKeyVersion struct{ ent.Schema }

func (TransitKeyVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "transit_key_versions"}}
}

func (TransitKeyVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid"),
		field.String("key_uid"),
		field.Int("version"),
		field.String("key_fingerprint"),
		field.Bytes("ciphertext"),
		field.Bytes("nonce"),
		field.Time("created_at"),
	}
}

func (TransitKeyVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("key_uid", "version").Unique(),
	}
}
