package topic

const (
	AgentApplicationCreated       = "p9-operator-node01-agent-application.created"        // 会员提交分成代理申请（用于通知分站后台）
	AgentApplicationStatusChanged = "p9-operator-node01-agent-application.status-changed" // 分成代理申请状态变更（自动审核或人工审核后的结果通知）

	AgentCreate = "p9-operator-node01-agent.create" // 新增代理事件

	AgentUserLoginFail    = "p9-operator-node01-agent-user.login.fail"
	AgentUserLoginSuccess = "p9-operator-node01-agent-user.login.success"

	CryptoTransactionDetected = "crypto.transaction.detected" // 加密货币交易监控: 检测到交易

	GameUserActive                  = "p9-operator-node01-game-user.active"                     // 会员上线
	GameUserAlertRaise              = "p9-operator-node01-game-user.alert.raise"                // 会员提醒触发(登录/存款/提款)
	GameUserAutoRankReCalculate     = "p9-operator-node01-game-user.auto-rank.recalculate"      // 会员自动层级需要重新计算
	GameUserDailyFirstActive        = "p9-operator-node01-game-user.daily.first-active"         // 会员每日首次活动(登录,心跳等活动)
	GameUserDepositOrderApproved    = "p9-operator-node01-game-user.deposit-order.approved"     // 会员存款订单审核通过
	GameUserDepositOrderApprovedDLQ = "p9-operator-node01-game-user.deposit-order.approved.dlq" // 存款入账失败死信队列
	GameUserDepositOrderCreated     = "p9-operator-node01-game-user.deposit-order.created"      // 会员存款订单生成
	GameUserGameOrderCreated        = "p9-operator-node01-game-user.game-order.created"         // 会员游戏订单创建(只标记已下注,不管是否结算)
	GameUserGameOrderSettled        = "p9-operator-node01-game-user.game-order.settled"         // 会员游戏订单结算
	GameUserHeartbeat               = "p9-operator-node01-game-user.heartbeat"                  // 会员心跳
	GameUserLoginFail               = "p9-operator-node01-game-user.login.fail"                 // 会员登录失败
	GameUserLoginSuccess            = "p9-operator-node01-game-user.login.success"              // 会员登录成功
	GameUserAutoUnfreeze            = "p9-operator-node01-game-user.auto-unfreeze"              // 会员自动解冻
	GameUserRegister                = "p9-operator-node01-game-user.register"                   // 会员账号注册
	GameUserSecurityCodeSendAck     = "p9-operator-node01-game-user.security-code.send-ack"     // 会员验证码发送任务确认
	GameUserSecurityCodeSendReq     = "p9-operator-node01-game-user.security-code.send-req"     // 会员验证码发送任务请求
	GameUserTaskClaimed             = "p9-operator-node01-game-user.task.claimed"               // 会员任务奖励已手动领取
	GameUserTaskDone                = "p9-operator-node01-game-user.task.done"                  // 会员任务完成
	GameUserTaskPayout              = "p9-operator-node01-game-user.task.payout"                // 会员任务奖励派发
	GameUserTaskPayoutDLQ           = "p9-operator-node01-game-user.task.payout.dlq"            // 会员任务奖励派发失败队列
	GameUserWithdrawOrderApproved   = "p9-operator-node01-game-user.withdraw-order.approved"    // 会员提款订单审核通过
	GameUserWithdrawOrderCreated    = "p9-operator-node01-game-user.withdraw-order.created"     // 会员提款订单生成
	OperatorActivityCheckIn         = "p9-operator-node01-game-user.checkin"                    // 会员签到事件（签到RPC写记录后发布，引擎消费建单）

	MessageTaskCreate = "p9-operator-node01-message-task.create" // 创建通知任务

	NoticeSend = "p9-operator-node01-notice.send" // 通用发送消息通知

	AgentCommissionPayout = "p9-operator-node01-agent.commission.payout" // 代理佣金发放

	PartnerAdvertisementClose = "p9-operator-node01-advertisement.close" // 分站广告停用
	PartnerAdvertisementOpen  = "p9-operator-node01-advertisement.open"  // 分站广告开启

	PartnerCreated = "p9-operator-node01-partner.created" // 分站创建成功

	PartnerMaintenanceAlertQuit = "p9-operator-node01-partner.maintenance.alert-quit" // 分站踢掉所有会员提醒
	PartnerMaintenanceEnd       = "p9-operator-node01-partner.maintenance.end"        // 分站停止维护
	PartnerMaintenanceForceQuit = "p9-operator-node01-partner.maintenance.force-quit" // 分站踢掉所有会员
	PartnerMaintenanceStart     = "p9-operator-node01-partner.maintenance.start"      // 分站开始维护

	PartnerNoticeRecallStatus = "p9-operator-node01-partner-user.notice.recall.status" // 分站回访通知状态修改

	OperatorActivityAutoApply = "p9-operator-node01-operator.activity.auto-apply" // 会员自动参与活动
	OperatorActivityClose     = "p9-operator-node01-operator.activity.close"      // 分站活动关闭
	OperatorActivityCycle     = "p9-operator-node01-operator.activity.cycle"      // 分站活动循环
	OperatorActivityOpen      = "p9-operator-node01-operator.activity.open"       // 分站活动开启

	OperatorActivityOrderApproved = "p9-operator-node01-activity-order.approved" // 活动订单审核通过(人工或机器审核)
	OperatorActivityOrderClaimed  = "p9-operator-node01-activity-order.claimed"  // 活动订单奖励手动领取
	OperatorActivityOrderCreated  = "p9-operator-node01-activity-order.created"  // 活动订单创建通知：创建活动订单触发
	OperatorActivityOrderPending  = "p9-operator-node01-activity-order.pending"  // 活动订单奖励待发放
	OperatorActivityOrderPayout   = "p9-operator-node01-activity-order.payout"   // 活动订单奖励发放

	PartnerPromotionRefVisit = "partner.promotion-ref.visit" // 推广链接访问(访问推广链接后触发)

	PartnerSettlementDaily       = "p9-operator-node01-partner.settlement.daily"        // 分站每日结算
	PartnerSettlementDailyCancel = "p9-operator-node01-partner.settlement.daily.cancel" // 取消分站每日结算(该事件是用于删除分站每日结算的幂等锁，只需要重新再发一个分站每日结算事件，就可以重新再计算)

	PartnerUserLoginFail    = "p9-operator-node01-partner-user.login.fail"
	PartnerUserLoginSuccess = "p9-operator-node01-partner-user.login.success"

	PaymentGatewayDepositOrderDetected  = "p9-operator-node01-payment-gateway.deposit-order.detected"  // 支付网关发现存款订单(订单状态改变,订单处理结果在payload中定义)
	PaymentGatewayWithdrawOrderDetected = "p9-operator-node01-payment-gateway.withdraw-order.detected" // 支付网关发现提款订单(订单状态改变,订单处理结果在payload中定义)

	RiskControlRiskAlert = "p9-operator-node01-risk-control.risk.alert" // 风险包括风控规则触发

	SystemError = "p9-operator-node01-system-error"

	// 任务相关
	BirthdateUpdated          = "p9-operator-node01-member.birthdate_updated"           // 生日更新事件
	RealnameVerified          = "p9-operator-node01-member.realname_verified"           // 实名认证事件
	AvatarNicknameUpdated     = "p9-operator-node01-member.avatar_nickname_updated"     // 头像与昵称更新事件
	MobileBound               = "p9-operator-node01-member.mobile_bound"                // 手机绑定事件
	IDCPFVerified             = "p9-operator-node01-member.id_cpf_verified"             // ID/CPF 认证事件
	EmailVerified             = "p9-operator-node01-member.email_verified"              // 邮箱验证事件
	SocialMediaUpdated        = "p9-operator-node01-member.social_media_updated"        // 社交媒体更新事件
	ReferralRegisteredDeposit = "p9-operator-node01-member.referral_registered_deposit" // 下线会员注册并充值指定金额事件
	AgentApplicationApproved  = "p9-operator-node01-agent.application_approved"         // 代理申请通过事件
	WithdrawalSucceeded       = "p9-operator-node01-withdrawal.succeeded"               // 提现成功事件
	ChatMessageAccepted       = "p9-operator-node01-chat.message_accepted"              // 聊天消息被接受事件
)
