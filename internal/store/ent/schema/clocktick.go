package schema

import (
	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ClockTick sert uniquement à lire l'heure du serveur de base de données via
// une valeur par défaut SQL (CURRENT_TIMESTAMP) générée par Ent.
type ClockTick struct{ ent.Schema }

func (ClockTick) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "clock_ticks"}}
}

func (ClockTick) Fields() []ent.Field {
	return []ent.Field{
		field.Time("sampled_at").Annotations(entsql.Annotation{DefaultExpr: "CURRENT_TIMESTAMP"}),
	}
}

func (ClockTick) Indexes() []ent.Index {
	return []ent.Index{index.Fields("sampled_at")}
}
