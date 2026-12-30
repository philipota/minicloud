package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultSecretVersion defines the canonical Key Vault secret version metadata
// stored in the control-plane database. Encrypted values are kept in the central
// secrets table (via secrets.Service); this table only carries non-secret
// metadata (vault, name, version, attributes, tags) so a secret value never
// appears here.
type KeyVaultSecretVersion struct{ ent.Schema }

func (KeyVaultSecretVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_secret_versions"}}
}

func (KeyVaultSecretVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("vault_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("version").MaxLen(128),
		field.String("content_type").Default(""),
		field.JSON("tags", map[string]string{}).Optional(),
		field.Bool("enabled").Default(true),
		field.Int64("created").Default(0),
		field.Int64("updated").Default(0),
		field.Int64("nbf").Optional().Nillable(),
		field.Int64("exp").Optional().Nillable(),
	}
}

func (KeyVaultSecretVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "vault_uid", "name", "version").Unique(),
		index.Fields("tenant_uid", "vault_uid", "name"),
	}
}
