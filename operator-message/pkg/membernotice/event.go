package membernotice

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
)

var eventOperatorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// EventRequest 保存自动事件的业务语义，来源须由独立服务凭据核实，不是管理员身份。
type EventRequest struct {
	SourceCode   string            `json:"source_code"`   // 已认证业务来源，参与去重与内容摘要。
	EventNo      string            `json:"event_no"`      // 同来源同分站的稳定事件编号。
	OperatorCode string            `json:"operator_code"` // 业务调用方已授权的接收分站。
	MemberID     int64             `json:"member_id"`     // 调用方确认属于该分站的接收会员ID。
	EventType    string            `json:"event_type"`    // 固定模板编码，不接受任意正文。
	Params       map[string]string `json:"params"`        // 当前事件的业务参数，按模板严格校验。
	ScheduledAt  int64             `json:"scheduled_at"`  // 通知计划Unix毫秒，0立即。
	ExpiresAt    int64             `json:"expires_at"`    // 通知过期Unix毫秒，0不过期。
}

// PrepareEvent 校验并复制业务输入，摘要不含翻译文案，避免修改模板后原事件重试被误判冲突。
func PrepareEvent(in EventRequest) (*EventRequest, string, error) {
	if !requestPattern.MatchString(in.SourceCode) || !requestPattern.MatchString(in.EventNo) {
		return nil, "", errors.New("业务来源和事件编号须为1～64位字母、数字、下划线或短横线")
	}
	if !eventOperatorPattern.MatchString(in.OperatorCode) || in.MemberID <= 0 {
		return nil, "", errors.New("自动通知分站编码或会员ID无效")
	}
	if in.ScheduledAt < 0 || in.ExpiresAt < 0 || in.ScheduledAt > 253402300799999 || in.ExpiresAt > 253402300799999 {
		return nil, "", errors.New("时间须为0或有效的Unix毫秒时间戳")
	}
	if err := validateTemplateParams(in.EventType, in.Params); err != nil { // 仅校验当前事件，不要求其他业务字段。
		return nil, "", err
	}
	in.Params = maps.Clone(in.Params) // 保留原参数，不修改调用方；后续渲染和摘要使用同一份副本。
	data, err := json.Marshal(in)     // JSON对map键排序，参数顺序不影响内容摘要。
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(data) // 保留业务语义摘要，不保存密钥或原始RPC报文。
	return &in, hex.EncodeToString(hash[:]), nil
}

// EventRequestNo 为原有请求唯一索引生成来源隔离编号，避免不同业务同号冲突或冒用管理员编号。
func EventRequestNo(source, eventNo string) string {
	hash := sha256.Sum256([]byte(source + "\x00" + eventNo)) // 分隔符不属于合法编号字符，避免拼接歧义。
	return hex.EncodeToString(hash[:])
}
