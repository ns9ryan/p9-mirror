package types

// ActivitySettings 活动配置（JSON 存储）
type ActivitySettings struct {
	DepositRewardType DepositRewardType `json:"deposit_reward_type"` // 充值奖励类型
	BetClaimMode      BetClaimMode      `json:"bet_claim_mode"`      // 投注奖励领取模式

	BonusMode     BonusMode      `json:"bonus_mode"`               // 奖励模式
	RewardSchemas []RewardSchema `json:"reward_schemas,omitempty"` // 奖励阶梯规则

	// 推荐活动专用
	ReferConfig *ReferConfig `json:"refer_config,omitempty"` // 推荐活动配置

	// 幸运转盘配置
	LuckWheel *LuckWheelConfig `json:"luck_wheel,omitempty"` // 幸运转盘配置

	// 签到活动配置
	CheckIn *CheckInConfig `json:"check_in,omitempty"` // 签到活动专用配置
}

// CheckInMemberScope 签到参与条件
type CheckInMemberScope int

const (
	CheckInScopeAll    CheckInMemberScope = 1 // 全部会员
	CheckInScopeNewbie CheckInMemberScope = 2 // 新注册会员（活动有效期内注册）
)

// CheckInConfig 签到活动整体配置
type CheckInConfig struct {
	Mode          CheckInMode        `json:"mode"`            // 1=连续签到 2=累计签到
	MemberScope   CheckInMemberScope `json:"member_scope"`    // 参与条件：1=全部 2=新注册会员
	CycleDays     int                `json:"cycle_days"`      // 签到周期天数（前端预设 7/15/30/100，可自定义）
	ForceResetDay int                `json:"force_reset_day"` // 强制重置日（每月几号），0=不重置；仅累计模式可选
	RewardMode    CheckInRewardMode  `json:"reward_mode"`     // 1=阶梯 2=VIP分组

	// 阶梯模式（RewardMode=1 时使用；VipGroups 为空）
	DaySchemas []CheckInDaySchema `json:"day_schemas,omitempty"`

	// VIP分组模式（RewardMode=2 时使用；DaySchemas 为空）
	VipGroups []CheckInVipGroup `json:"vip_groups,omitempty"`
}

// CheckInDaySchema 单天奖励配置
// 对应原型表格列：天 | 类型(固定) | 奖励金额 | 完成充值金额 | 完成有效投注 | 额外奖励
type CheckInDaySchema struct {
	Day         int   `json:"day"`          // 第几天（1-based，1 ~ CycleDays）
	Amount      int64 `json:"amount"`       // 固定模式基础奖励（最小货币单位），签到即得
	ExtraAmount int64 `json:"extra_amount"` // 额外奖励金额（满足充值/投注条件后可得），0=无
	MinDeposit  int64 `json:"min_deposit"`  // 领取额外奖励的最低当日充值，0=不要求
	MinWagering int64 `json:"min_wagering"` // 领取额外奖励的最低当日有效投注，0=不要求

	// 奖励类型：1=固定（默认，向下兼容旧数据）2=随机
	RewardType CheckInRewardType `json:"reward_type,omitempty"`
	// 随机模式最小金额（RewardType=2 时有效）
	MinAmount int64 `json:"min_amount,omitempty"`
	// 随机模式最大金额（RewardType=2 时有效）
	MaxAmount int64 `json:"max_amount,omitempty"`
}

// CheckInVipGroup VIP 等级分组奖励
// 原型为"VIP 配置块"：一个块可挂多个 VIP 等级（如 VIP0/VIP1/VIP2），共用一套天数阶梯
type CheckInVipGroup struct {
	VipLevels  []int64            `json:"vip_levels"`  // 该块包含的 VIP 等级，如 [0,1,2]
	DaySchemas []CheckInDaySchema `json:"day_schemas"` // 该组每天的奖励配置，长度 = CycleDays
}

// LuckWheelConfig 幸运转盘配置
type LuckWheelConfig struct {
	// 幸运转盘：达标送抽奖机会；RewardSchemas 为奖池（Amount=奖金，Rate=权重）
	// WheelTriggerMode：1=仅投注、2=仅充值、3=投注|充值（任一达标即可）
	WheelTriggerMode WheelTriggerMode `json:"wheel_trigger_mode"`
	BetSchemas       []RewardSchema   `json:"bet_schemas"`     // Threshold=累计门槛，Amount=赠送次数（默认1）
	DepositSchemas   []RewardSchema   `json:"deposit_schemas"` // Threshold=累计门槛，Amount=赠送次数（默认1）
}

// RewardSchema 奖励阶梯规则
type RewardSchema struct {
	ID        int64 `json:"id"`
	Threshold int64 `json:"threshold"` // 累计门槛
	Amount    int64 `json:"amount"`    // 赠送次数
	Rate      int   `json:"rate"`      // 概率
	MaxBonus  int64 `json:"max_bonus"` // 最大奖励
	MinBonus  int64 `json:"min_bonus"` // 最小奖励
	Count     int   `json:"count"`     // 赠送次数
}

// LimitConfig 次数限制
type LimitConfig struct {
	PerUser  int `json:"per_user"`  // 每人
	PerDay   int `json:"per_day"`   // 每天
	PerWeek  int `json:"per_week"`  // 每周
	PerMonth int `json:"per_month"` // 每月
	PerCycle int `json:"per_cycle"` // 周期
	Total    int `json:"total"`
}

// ReferConfig 推荐活动配置
type ReferConfig struct {
	MinDepositAmount int64 `json:"min_deposit_amount"` // 最低充值金额
	MinBetAmount     int64 `json:"min_bet_amount"`     // 最低投注金额
	IPLimit          int   `json:"ip_limit"`           // IP限制
	DeviceLimit      int   `json:"device_limit"`       // 设备限制
}
