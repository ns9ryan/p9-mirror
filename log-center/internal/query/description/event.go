package description

import "encoding/json"

// Event 包含生成审计变更文案所需的事件信息。
type Event struct {
	ActionKey      string
	ActionName     string
	ActorAccount   string
	ActorID        string
	EventType      string
	Source         string
	Status         string
	Target         *Target
	BeforeSnapshot json.RawMessage
	AfterSnapshot  json.RawMessage
	DisplayRules   json.RawMessage
}

// Target 是审计操作的业务对象。
type Target struct {
	Type string
	ID   string
}
