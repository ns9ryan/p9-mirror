// Package schema describes the tables of the ns9-game-vendor database.
//
// Business columns are nullable with a zero default: NULLs exist in the data copied from MySQL, and ent reads
// NULL as the zero value. JSON is kept as text because the back office passes it through unchanged.
package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/mixin"
)

func table(name string) []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: name}}
}

func num(name string) ent.Field { return field.Int64(name).Optional().Default(0) }
func str(name string) ent.Field { return field.String(name).Optional().Default("") }
func text(name string) ent.Field {
	return field.Text(name).Optional().Default("")
}

// Wide catalog tables list their columns once, shared with the _deleted copy. Those lists must match
// internal/logic/bowide/specs.go.

// ids is the int64 primary key every table has.
type ids struct{ mixin.Schema }

func (ids) Fields() []ent.Field { return []ent.Field{field.Int64("id")} }

// audit are the creator/updater columns of the wide catalog tables.
type audit struct{ mixin.Schema }

func (audit) Fields() []ent.Field {
	return []ent.Field{num("update_utype"), num("update_uid"), num("updates"), num("update_at"),
		num("create_utype"), num("create_uid"), num("create_at")}
}

// deleted are the columns a *_deleted archive adds to its live twin.
type deleted struct{ mixin.Schema }

func (deleted) Fields() []ent.Field {
	return []ent.Field{num("delete_utype"), num("delete_uid"), str("delete_notes"), num("delete_at")}
}

// Vendor code mappings: "this vendor calls our <currency|device|language> X by this code". The <x>_id column
// is a string holding the id of the row in the ns9 database (no foreign key: it is another database).

type mappingStamps struct{ mixin.Schema }

func (mappingStamps) Fields() []ent.Field {
	return []ent.Field{
		str("ven_code"),
		// NULL in real rows
		field.Int64("create_at").StorageKey("createAt").Optional().Nillable(),
		field.Int64("update_at").StorageKey("updateAt").Optional().Nillable(),
	}
}

type mappingArchive struct{ mixin.Schema }

func (mappingArchive) Fields() []ent.Field { return []ent.Field{str("delete_notes"), num("delete_at")} }

// Timestamps of the tables the gateway itself owns, in unix milliseconds.

func nowMilli() int64 { return time.Now().UnixMilli() }

func createdAt(name string) ent.Field { return field.Int64(name).DefaultFunc(nowMilli) }
func updatedAt(name string) ent.Field {
	return field.Int64(name).DefaultFunc(nowMilli).UpdateDefault(nowMilli)
}
