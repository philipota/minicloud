package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type RateLimitBucket struct{ ent.Schema }

func (RateLimitBucket) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "rate_limit_buckets"}}
}

func (RateLimitBucket) Fields() []ent.Field {
	return []ent.Field{
		field.String("bucket_key").MaxLen(128).Unique(),
		field.String("scope").MaxLen(32),
		field.Time("first_at"),
		field.Int("failures").Default(0),
		field.Time("blocked_until").Optional().Nillable(),
		field.Time("updated_at"),
	}
}

func (RateLimitBucket) Indexes() []ent.Index {
	return []ent.Index{index.Fields("blocked_until")}
}
