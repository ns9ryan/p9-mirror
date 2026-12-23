// 本文件定义 Location 字段的生成器映射，保留原始 JSON 值类型。
package mongomodel

import (
	"encoding/json"

	"github.com/xpwu/go-mongodb/fields"
)

// LocationField 是 location 的查询字段类型，字段值继续使用 json.RawMessage。
type LocationField = *fields.BaseField[json.RawMessage]

// NewLocationField 创建 location 的字段辅助类型，保留原有 BSON 编码。
func NewLocationField(name string) LocationField {
	return fields.NewBaseField[json.RawMessage](name)
}
