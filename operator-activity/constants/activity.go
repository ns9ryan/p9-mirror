package constants

import "github.com/google/uuid"

const (
	ActivityOrderPrefix = "PAO" // 活动订单前缀
)

// 活动订单工作流常量
const (
	// 订单工作流任务队列名称
	WorkflowQueueName = "order_queue"
	// 用户领取信号
	WorkflowUserClaimSignal = "userClaim"
	// 用户审核信号
	WorkflowUserAuditSignal = "userAudit"
)

// ActivityRewardNameSpaceOID 活动奖励入账 OperationId 专用命名空间，保证同一 orderNo 派生出同一 UUID。
var ActivityRewardNameSpaceOID = uuid.MustParse("a7c3e91f-4b3d-4e8a-9f15-6d0c8b3a2e75")
