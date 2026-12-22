package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type OperationIdempotency struct{ ent.Schema }

func (OperationIdempotency) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "operation_idempotencies"}}
}

func (OperationIdempotency) Fields() []ent.Field {
	return []ent.Field{
		field.String("key_hash").MaxLen(128).Unique(),
		field.String("operation_uid").MaxLen(64),
		field.Time("created_at"),
	}
}
