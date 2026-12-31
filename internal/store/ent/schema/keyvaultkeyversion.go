package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultKeyVersion defines the canonical Key Vault key version metadata
// stored in the control-plane database. Private/symmetric key material is never
// stored here: it is sealed by secrets.Service under a key:// ref and kept in
// the central secrets table. This table only carries non-secret metadata and
// public JWK material.
type KeyVaultKeyVersion struct{ ent.Schema }

func (KeyVaultKeyVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_key_versions"}}
}

func (KeyVaultKeyVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("vault_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("version").MaxLen(128),
		field.String("kty").MaxLen(16),
		field.Int("key_size").Default(0),
		field.String("curve").MaxLen(32).Default(""),
		field.JSON("key_ops", []string{}).Optional(),
		field.String("public_n").Default(""),
		field.String("public_e").Default(""),
		field.String("public_crv").Default(""),
		field.String("public_x").Default(""),
		field.String("public_y").Default(""),
		field.Bool("enabled").Default(true),
		field.Bool("exportable").Default(false),
		field.Int64("created").Default(0),
		field.Int64("updated").Default(0),
		field.Int64("nbf").Optional().Nillable(),
		field.Int64("exp").Optional().Nillable(),
		field.JSON("tags", map[string]string{}).Optional(),
	}
}

func (KeyVaultKeyVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "vault_uid", "name", "version").Unique(),
		index.Fields("tenant_uid", "vault_uid", "name"),
	}
}
