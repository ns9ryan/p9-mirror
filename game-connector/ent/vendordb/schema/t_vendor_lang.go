package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type langCols struct{ mixin.Schema }

func (langCols) Fields() []ent.Field { return []ent.Field{str("ven_lang"), str("lang_id")} }

type VendorLang struct{ ent.Schema }

func (VendorLang) Annotations() []schema.Annotation { return table("t_vendor_lang") }
func (VendorLang) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, mappingStamps{}, langCols{}} }

type VendorLangDeleted struct{ ent.Schema }

func (VendorLangDeleted) Annotations() []schema.Annotation { return table("t_vendor_lang_deleted") }
func (VendorLangDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, mappingStamps{}, langCols{}, mappingArchive{}}
}
