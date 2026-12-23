package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type deviceCols struct{ mixin.Schema }

func (deviceCols) Fields() []ent.Field { return []ent.Field{str("ven_device"), str("device_id")} }

type VendorDevice struct{ ent.Schema }

func (VendorDevice) Annotations() []schema.Annotation { return table("t_vendor_device") }
func (VendorDevice) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, mappingStamps{}, deviceCols{}} }

type VendorDeviceDeleted struct{ ent.Schema }

func (VendorDeviceDeleted) Annotations() []schema.Annotation { return table("t_vendor_device_deleted") }
func (VendorDeviceDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, mappingStamps{}, deviceCols{}, mappingArchive{}}
}
