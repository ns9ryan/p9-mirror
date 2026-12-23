package nums

type AgentStatus int

const (
	AgentStatusNormal   AgentStatus = 1 // 正常
	AgentStatusFrozen   AgentStatus = 2 // 冻结
	AgentStatusDisabled AgentStatus = 3 // 禁用
)

type AgentPayoutRestriction int

const (
	AgentPayoutUnrestricted AgentPayoutRestriction = 1 // 不限制出款
	AgentPayoutRestrictSelf AgentPayoutRestriction = 2 // 限制本人出款
	AgentPayoutRestrictLine AgentPayoutRestriction = 3 // 限制全线出款
)
