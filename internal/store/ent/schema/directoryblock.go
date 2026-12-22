package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DirectoryBlock defines the directory_blocks entity.
type DirectoryBlock struct{ ent.Schema }

func (DirectoryBlock) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "directory_blocks"}}
}

func (DirectoryBlock) Fields() []ent.Field {
	return []ent.Field{
		field.String("tenant_uid").MaxLen(64),
		field.String("subject").MaxLen(191),
		field.String("email").MaxLen(320).Default(""),
		field.Time("blocked_at"),
	}
}

func (DirectoryBlock) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_uid", "subject").Unique(),
		index.Fields("tenant_uid", "email"),
	}
}
