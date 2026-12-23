package constants

const (
	//1现金代理 2信用代理
	AgentTypeCash   = 1
	AgentTypeCredit = 2
)

// 存款订单状态（status），与 operator-crm constants/member_deposit_order.go 保持一致
const (
	DepositOrderStatusPending    = int32(1)  // 待审核（通用待审状态）
	DepositOrderStatusFrozen     = int32(2)  // 冻结
	DepositOrderStatusUnfrozen   = int32(3)  // 解冻
	DepositOrderStatusApproved   = int32(4)  // 通过（ApproveMemberDepositOrder 返回此值时触发推荐人存款事件）
	DepositOrderStatusRejected   = int32(5)  // 拒绝
	DepositOrderStatusPaySuccess = int32(6)  // 支付成功
	DepositOrderStatusPayFailed  = int32(7)  // 支付失败
	DepositOrderStatusPayReject  = int32(8)  // 支付拒绝
	DepositOrderStatusPending1st = int32(11) // 待一审
	DepositOrderStatusPending2nd = int32(12) // 待二审
)
