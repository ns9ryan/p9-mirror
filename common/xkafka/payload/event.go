package payload

import "time"

type SingleMemberEvent struct {
	MemberGlobalID string    `json:"member_global_id"` // 会员全局 ID
	EventType      string    `json:"event_type"`       // 事件类型
	OperatorCode   string    `json:"operator_code"`    // 分站标识，必填
	MemberID       int64     `json:"member_id"`        // 会员ID
	OccurredAt     time.Time `json:"occurred_at"`      // 业务事实发生时间
	PublishedAt    time.Time `json:"published_at"`     // 事件发布时间
	TraceID        string    `json:"trace_id"`         // 链路追踪ID，可选
	Udid           string    `json:"udid"`             // 设备唯一标识，可选
	DeviceType     string    `json:"device_type"`      // 客户端设备类型，可选
}

const (
	DeviceTypePC      = "PC"      // PC网页
	DeviceTypeMobile  = "Mobile"  // 移动端网页
	DeviceTypeAndroid = "Android" // Android
	DeviceTypeiOS     = "iOS"     // iOS
	DeviceTypeUnknown = "Unknown" // 未知
)

// device 例：Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36
// 解析出设备类型 PC网页、移动端网页、Android、iOS
func ParseDeviceType(device string) string {
	if device == "" {
		return DeviceTypeUnknown
	}
	if contains(device, "Windows") || contains(device, "Macintosh") || contains(device, "Linux") {
		return DeviceTypePC
	}
	if contains(device, "iPhone") || contains(device, "iPad") {
		return DeviceTypeiOS
	}
	if contains(device, "Android") {
		return DeviceTypeAndroid
	}
	return DeviceTypeMobile
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || (len(s) > len(substr) && (s[:len(substr)] == substr || contains(s[1:], substr))))
}
