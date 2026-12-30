package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultCertificateVersion defines the canonical Key Vault certificate
// version metadata stored in the control-plane database. It carries only the
// public certificate DER and metadata; a private key is never stored here.
type KeyVaultCertificateVersion struct{ ent.Schema }

func (KeyVaultCertificateVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_certificate_versions"}}
}

func (KeyVaultCertificateVersion) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64),
		field.String("vault_uid").MaxLen(64),
		field.String("name").MaxLen(128),
		field.String("version").MaxLen(128),
		field.Bytes("cer").Optional(),
		field.String("content_type").Default(""),
		field.String("kid").Default(""),
		field.String("sid").Default(""),
		field.Bool("enabled").Default(true),
		field.Int64("created").Default(0),
		field.Int64("updated").Default(0),
		field.Int64("nbf").Optional().Nillable(),
		field.Int64("exp").Optional().Nillable(),
		field.JSON("tags", map[string]string{}).Optional(),
		field.Bytes("policy").Optional(),
	}
}

func (KeyVaultCertificateVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "vault_uid", "name", "version").Unique(),
		index.Fields("tenant_uid", "vault_uid", "name"),
	}
}
