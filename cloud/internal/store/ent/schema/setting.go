package schema

import (
	"encoding/json"

	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// Setting defines the settings entity.
type Setting struct{ ent.Schema }

func (Setting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "settings"}}
}

func (Setting) Fields() []ent.Field {
	return []ent.Field{
		field.String("section").MaxLen(128).Unique(),
		field.Int64("version"),
		field.JSON("value", json.RawMessage{}).Optional(),
		field.String("updated_by").MaxLen(64).Default(""),
		field.Time("updated_at"),
	}
}
