package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type vendorCols struct{ mixin.Schema }

func (vendorCols) Fields() []ent.Field {
	return []ent.Field{str("code"), str("abbr"), str("name"), num("status"), str("notes"), num("weight"),
		text("settings"), text("extra"), text("ips"), num("chan_id"), str("logo")}
}

type Vendor struct{ ent.Schema }

func (Vendor) Annotations() []schema.Annotation { return table("t_vendor") }
func (Vendor) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, vendorCols{}, audit{}} }

type VendorDeleted struct{ ent.Schema }

func (VendorDeleted) Annotations() []schema.Annotation { return table("t_vendor_deleted") }
func (VendorDeleted) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, vendorCols{}, audit{}, deleted{}} }
