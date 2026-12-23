package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type currCols struct{ mixin.Schema }

func (currCols) Fields() []ent.Field { return []ent.Field{str("ven_curr"), str("curr_id")} }

type VendorCurr struct{ ent.Schema }

func (VendorCurr) Annotations() []schema.Annotation { return table("t_vendor_curr") }
func (VendorCurr) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, mappingStamps{}, currCols{}} }

type VendorCurrDeleted struct{ ent.Schema }

func (VendorCurrDeleted) Annotations() []schema.Annotation { return table("t_vendor_curr_deleted") }
func (VendorCurrDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, mappingStamps{}, currCols{}, mappingArchive{}}
}
