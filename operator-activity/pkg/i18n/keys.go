package i18n

// 错误文案 i18n key，由 API 层翻译。
const (
	Unauthorized = "common.unauthorized"
	InvalidParam = "common.invalidParam"

	InvalidType               = "activity.invalidType"
	InvalidApplyMode          = "activity.invalidApplyMode"
	InvalidSection            = "activity.invalidSection"
	LuckWheelSettingsRequired = "activity.luckWheelSettingsRequired"
	NotDraft                  = "activity.notDraft"
	ActivityClosed            = "activity.closed"
	NotFound                  = "activity.notFound"
	OrderNotFound             = "activity.orderNotFound"
	InvalidID                 = "activity.invalidId"
	OrderNotPending           = "activity.orderNotPending"
	OrderNotPendingClaim      = "activity.orderNotPendingClaim"
	OrderClaimExpired         = "activity.orderClaimExpired"
	ActivityEngineDisabled    = "activity.engineDisabled"
	CheckInActivityOngoing    = "activity.checkInOngoing"
	CheckInCycleCompleted     = "activity.checkInCycleCompleted"
	CheckInNotNewbie          = "activity.checkInNotNewbie"
	AlreadyParticipated       = "activity.alreadyParticipated"       // 您已经参与活动了
	NotManualApplyActivity    = "activity.notManualApplyActivity"    // 非手动参与活动
	InvalidParamMissIP        = "activity.invalidParamMissIP"        // IP为空
	InvalidParamMissUdid      = "activity.invalidParamMissUdid"      // 设备指纹为空
	ApplyLimitIPExceeded      = "activity.applyLimitIPExceeded"      // 同IP参与活动次数已达到
	ApplyLimitUdidExceeded    = "activity.applyLimitUdidExceeded"    // 同设备参与活动次数已达到
	DepositRewardTypeConflict = "activity.depositRewardTypeConflict" // 该充值类型已有草稿或进行中的活动
	OngoingTypeImmutable      = "activity.ongoingTypeImmutable"      // 进行中不可改活动类型或充值类型
	InvalidDepositRewardType  = "activity.invalidDepositRewardType"  // 充值类型无效
	ImmutableFieldChanged     = "activity.immutableFieldChanged"     // 进行中的活动不允许修改该字段

	// 领取奖励限制相关
	DepositClaimLimitNotMet  = "activity.depositClaimLimitNotMet"  // 完成充值才能领取奖励
	BankClaimLimitNotMet     = "activity.bankClaimLimitNotMet"     // 完成银行卡绑定才能领取奖励
	SmsClaimLimitNotMet      = "activity.smsClaimLimitNotMet"      // 完成短信验证才能领取奖励
	EmailClaimLimitNotMet    = "activity.emailClaimLimitNotMet"    // 完成邮箱验证才能领取奖励
	RealnameClaimLimitNotMet = "activity.realnameClaimLimitNotMet" // 完成姓名填写才能领取奖励
	// 签到活动相关
	CheckInSettingsRequired  = "activity.checkInSettingsRequired"  // 签到活动配置不能为空
	CheckInInvalidMode       = "activity.checkInInvalidMode"       // 签到方式无效
	CheckInInvalidRewardMode = "activity.checkInInvalidRewardMode" // 奖励方式无效
	CheckInApplyModeAuto     = "activity.checkInApplyModeAuto"     // 签到活动仅支持自动参与
	CheckInPayoutAuto        = "activity.checkInPayoutAuto"        // 签到活动仅支持自动派发奖励
	CheckInPayoutRealtime    = "activity.checkInPayoutRealtime"    // 签到活动派发时机固定为实时
	CheckInCycleModeInvalid  = "activity.checkInCycleMode"         // 连续签到必须循环，累计签到可不循环
)
