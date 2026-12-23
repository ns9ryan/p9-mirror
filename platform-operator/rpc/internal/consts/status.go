package consts

// Creation Status
const (
	// CreationStatusDraft 创建状态: 1草稿
	CreationStatusDraft int64 = 1
	// CreationStatusComplete 创建状态: 2已完成
	CreationStatusComplete int64 = 2
)

// Publish Status
const (
	// PublishStatusUnpublished 发布状态: 1未发布
	PublishStatusUnpublished int64 = 1
	// PublishStatusPublishing 发布状态: 2发布中
	PublishStatusPublishing int64 = 2
	// PublishStatusPublished 发布状态: 3已发布
	PublishStatusPublished int64 = 3
	// PublishStatusFailed 发布状态: 4发布失败
	PublishStatusFailed int64 = 4
)

// Operator Status
const (
	// OperatorStatusNormal 分站状态: 1正常
	OperatorStatusNormal int64 = 1
	// OperatorStatusPaused 分站状态: 2暂停
	OperatorStatusPaused int64 = 2
	// OperatorStatusClosed 分站状态: 3关闭
	OperatorStatusClosed int64 = 3
)
