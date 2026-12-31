package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// KeyVaultMigrationConflict records a sanitized migration conflict identifier
// (never a secret value) so operators can inspect and resolve it.
type KeyVaultMigrationConflict struct{ ent.Schema }

func (KeyVaultMigrationConflict) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "keyvault_migration_conflicts"}}
}

func (KeyVaultMigrationConflict) Fields() []ent.Field {
	return []ent.Field{
		field.String("uid").MaxLen(64).Unique(),
		field.String("tenant_uid").MaxLen(64).Default(""),
		field.String("scope").MaxLen(32),
		field.String("identifier").MaxLen(255),
		field.Time("created_at"),
	}
}

func (KeyVaultMigrationConflict) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("scope", "tenant_uid", "identifier").Unique(),
		index.Fields("tenant_uid", "scope"),
	}
}
