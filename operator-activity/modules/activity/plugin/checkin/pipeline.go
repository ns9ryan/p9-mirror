package checkin

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"oa.98ent.com/p9/operator-activity/modules/activity/pipeline"
	"oa.98ent.com/p9/operator-activity/modules/activity/pipeline/audit"
	"oa.98ent.com/p9/operator-activity/modules/activity/pipeline/condition"
	"oa.98ent.com/p9/operator-activity/modules/activity/pipeline/payout"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// BuildPipeline 组装签到活动评估流水线（引擎与审核回调共用）
func (s *Service) BuildPipeline(activity *types.Activity) plugin.ActivityPipeline {
	chain := condition.BuildBaseChain(activity, condition.BaseDeps{
		CycleMgr: s.deps.CycleMgr,
		Apps:     s.deps.Store,
		Limits:   s.deps.Store,
	})
	dayDurSec := s.getDayDurSec()
	chain.Add(&CheckInCondition{
		Store:     s.store,
		TzLoader:  s.crmServ,
		DayDurSec: dayDurSec,
	})

	return &plugin.StaticPipeline{
		CondChain: chain,
		RewardCalc: &CheckInRewardCalculator{
			Store:     s.store,
			TzLoader:  s.crmServ,
			DayDurSec: dayDurSec,
		},
		AuditStrat:  audit.BuildFromSettings(activity),
		PayoutStrat: payout.BuildFromSettings(activity, s.deps.Store, s.deps.Store, s.deps.Workflows),
	}
}

// CheckInCondition 签到专用条件：member_scope / VIP组匹配 / 活动匹配 / 今日已签到校验
type CheckInCondition struct {
	Store     CheckInStore
	TzLoader  TimeZoneLoader // 时区加载器（从分站配置读取）
	DayDurSec int64
}

// Name 条件名称
func (c *CheckInCondition) Name() string { return "checkin_condition" }

// Evaluate 评估条件
func (c *CheckInCondition) Evaluate(ctx *pipeline.EvalContext) pipeline.Result {
	cfg := ctx.Activity.Settings.CheckIn
	if cfg == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "no_checkin_config")
		return pipeline.ResultSkip
	}

	// member_scope 校验（新注册会员须在活动开放后注册）
	if cfg.MemberScope == types.CheckInScopeNewbie &&
		ctx.Activity.OpenAt != nil && !ctx.Member.RegisteredAt.IsZero() &&
		ctx.Member.RegisteredAt.Before(*ctx.Activity.OpenAt) {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "member_scope=newbie registered before open")
		return pipeline.ResultSkip
	}

	switch ctx.Event.GetEventType() {
	case EventCheckIn:
		return c.evaluateBase(ctx, cfg)
	case EventDeposit, EventBet:
		return c.evaluateExtra(ctx, cfg)
	}
	ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "unknown_event_type=%d", ctx.Event.GetEventType())
	return pipeline.ResultSkip
}

// evaluateBase 基础奖励路径：VIP组匹配
// 引擎会通过 LoadOngoingActivities 加载所有进行中的签到活动并遍历，
// 此处不再以事件携带的 ActivityID 做过滤（事件也不再携带该字段）。
//
// 同时检查"先充值后签到"场景：若今日充值/投注在签到前已达标，
// 则置位 ctx.ExtraEligible，让 RewardCalculator 一并返回 extra 奖励。
func (c *CheckInCondition) evaluateBase(ctx *pipeline.EvalContext, cfg *types.CheckInConfig) pipeline.Result {
	ciEvt, ok := ctx.Event.(*Event)
	if !ok {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "event_type_mismatch")
		return pipeline.ResultSkip
	}
	// VIP 分组模式：会员须命中任一分组
	if cfg.RewardMode == types.CheckInRewardVipGroup && !matchAnyVipGroup(cfg.VipGroups, ctx.Member) {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "vip_group_no_match")
		return pipeline.ResultSkip
	}

	// 检查今日是否已有充值/投注达到 extra 门槛（先充值后签到场景）
	schema := LookupDaySchema(cfg, ciEvt.GetDayOfCycle(), ctx.Member)
	if schema != nil && schema.ExtraAmount > 0 {
		metric, err := c.calcDailyMetric(ctx)
		if err != nil {
			ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "calc_metric_for_extra err=%v", err)
			return pipeline.ResultError
		}
		ctx.Metric = metric
		depositOk := schema.MinDeposit <= 0 || metric.DepositAmount >= schema.MinDeposit
		betOk := schema.MinWagering <= 0 || metric.BetAmount >= schema.MinWagering
		if depositOk && betOk {
			ctx.ExtraEligible = true
			ctx.StepLog.Cond(c.Name(), pipeline.ResultPass,
				"base day=%d extra_eligible deposit=%d bet=%d",
				ciEvt.GetDayOfCycle(), metric.DepositAmount, metric.BetAmount)
			return pipeline.ResultPass
		}
	}

	ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "base day=%d", ciEvt.GetDayOfCycle())
	return pipeline.ResultPass
}

// evaluateExtra 额外奖励路径：今日已签到 + 充值/投注达标
func (c *CheckInCondition) evaluateExtra(ctx *pipeline.EvalContext, cfg *types.CheckInConfig) pipeline.Result {
	// 先计算当日充值/投注指标（存入 EvalContext 供后续判断）
	metric, err := c.calcDailyMetric(ctx)
	if err != nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "calc_metric err=%v", err)
		return pipeline.ResultError
	}
	ctx.Metric = metric

	tz := LoadTimeZone(ctx.Context, c.TzLoader)
	today := CalendarDay(ctx.Event.GetEventTime(), tz, c.DayDurSec)
	record, err := c.Store.GetCheckInRecordByDay(ctx.Context, ctx.Activity.ID, ctx.Member.Code, today)
	if err != nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "get_record err=%v", err)
		return pipeline.ResultError
	}
	if record == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "not_checked_in_today")
		return pipeline.ResultSkip
	}

	schema := LookupDaySchema(cfg, record.DayOfCycle, ctx.Member)
	if schema == nil || schema.ExtraAmount <= 0 {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "no_extra_reward day=%d", record.DayOfCycle)
		return pipeline.ResultSkip
	}
	if schema.MinDeposit > 0 && metric.DepositAmount < schema.MinDeposit {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip,
			"deposit=%d < min=%d", metric.DepositAmount, schema.MinDeposit)
		return pipeline.ResultSkip
	}
	if schema.MinWagering > 0 && metric.BetAmount < schema.MinWagering {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip,
			"bet=%d < min=%d", metric.BetAmount, schema.MinWagering)
		return pipeline.ResultSkip
	}
	ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "extra day=%d", record.DayOfCycle)
	return pipeline.ResultPass
}

// calcDailyMetric 计算当日窗口的充值/投注累计（额外奖励判定用）
func (c *CheckInCondition) calcDailyMetric(ctx *pipeline.EvalContext) (*types.TriggerMetric, error) {
	tz := LoadTimeZone(ctx.Context, c.TzLoader)
	window := DailyWindow(ctx.Event.GetEventTime(), tz, c.DayDurSec)
	_, depositAmt, err := c.Store.SumDeposits(ctx.Context, ctx.Event.GetMemberID(), window)
	if err != nil {
		return nil, err
	}
	betAmt, err := c.Store.SumBets(ctx.Context, ctx.Event.GetMemberID(), window)
	if err != nil {
		return nil, err
	}
	return &types.TriggerMetric{
		DepositAmount:     depositAmt,
		CumulativeDeposit: depositAmt,
		BetAmount:         betAmt,
		CumulativeBet:     betAmt,
	}, nil
}

// CheckInRewardCalculator 签到奖励计算器：按事件类型返回 base/extra RewardItem
type CheckInRewardCalculator struct {
	Store     CheckInStore
	TzLoader  TimeZoneLoader // 时区加载器
	DayDurSec int64
}

// Calculate 计算奖励项
func (c *CheckInRewardCalculator) Calculate(ctx *pipeline.EvalContext) ([]types.RewardItem, error) {
	cfg := ctx.Activity.Settings.CheckIn
	if cfg == nil {
		return nil, nil
	}
	switch ctx.Event.GetEventType() {
	case EventCheckIn:
		return c.calcBaseReward(ctx, cfg)
	case EventDeposit, EventBet:
		return c.calcExtraReward(ctx, cfg)
	}
	return nil, nil
}

// calcBaseReward 基础奖励：按 day_of_cycle 匹配阶梯（或 VIP 组阶梯）
//
// 若 ctx.ExtraEligible 为 true（先充值后签到场景，由 evaluateBase 置位），
// 则同时追加 extra RewardItem，幂等 key 与充值/投注路径保持一致。
func (c *CheckInRewardCalculator) calcBaseReward(ctx *pipeline.EvalContext, cfg *types.CheckInConfig) ([]types.RewardItem, error) {
	ciEvt, ok := ctx.Event.(*Event)
	if !ok {
		return nil, nil
	}
	schema := LookupDaySchema(cfg, ciEvt.GetDayOfCycle(), ctx.Member)
	if schema == nil {
		return nil, nil
	}
	amount := ResolveBaseAmount(schema)
	if amount <= 0 {
		return nil, nil
	}
	key := fmt.Sprintf("checkin:%d:%s:%s:base", ctx.Activity.ID, ctx.Member.Code, ciEvt.GetCalendarDay())
	items := []types.RewardItem{{
		SchemaID:       int64(schema.Day),
		Amount:         amount,
		Remark:         fmt.Sprintf("checkin base day=%d round=%d", schema.Day, ciEvt.GetCycleRound()),
		IdempotencyKey: key,
	}}

	// 先充值后签到：今日指标已达标，补发 extra 奖励
	if ctx.ExtraEligible && schema.ExtraAmount > 0 {
		extraKey := fmt.Sprintf("checkin:%d:%s:%s:extra", ctx.Activity.ID, ctx.Member.Code, ciEvt.GetCalendarDay())
		items = append(items, types.RewardItem{
			SchemaID:       int64(schema.Day),
			Amount:         schema.ExtraAmount,
			Remark:         fmt.Sprintf("checkin extra day=%d deposit=%d wagering=%d", schema.Day, ctx.Metric.DepositAmount, ctx.Metric.BetAmount),
			IdempotencyKey: extraKey,
		})
	}

	return items, nil
}

// ResolveBaseAmount 根据奖励类型计算实际基础奖励金额
// 1=固定（默认，向下兼容旧数据）；2=随机，在 [MinAmount, MaxAmount] 闭区间均匀取值
func ResolveBaseAmount(schema *types.CheckInDaySchema) int64 {
	if schema.RewardType == types.CheckInRewardTypeRandom {
		if schema.MinAmount <= 0 {
			return 0
		}
		if schema.MaxAmount <= schema.MinAmount {
			return schema.MinAmount
		}
		spread := schema.MaxAmount - schema.MinAmount
		n, err := rand.Int(rand.Reader, big.NewInt(spread+1))
		if err != nil {
			// crypto/rand 失败时降级为最小值，保证签到不因随机源故障被阻断
			return schema.MinAmount
		}
		return schema.MinAmount + n.Int64()
	}
	// 固定模式（默认）
	return schema.Amount
}

// calcExtraReward 额外奖励：当日充值/投注达标后补发
func (c *CheckInRewardCalculator) calcExtraReward(ctx *pipeline.EvalContext, cfg *types.CheckInConfig) ([]types.RewardItem, error) {
	tz := LoadTimeZone(ctx.Context, c.TzLoader)
	today := CalendarDay(ctx.Event.GetEventTime(), tz, c.DayDurSec)
	record, err := c.Store.GetCheckInRecordByDay(ctx.Context, ctx.Activity.ID, ctx.Member.Code, today)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	schema := LookupDaySchema(cfg, record.DayOfCycle, ctx.Member)
	if schema == nil || schema.ExtraAmount <= 0 {
		return nil, nil
	}
	key := fmt.Sprintf("checkin:%d:%s:%s:extra", ctx.Activity.ID, ctx.Member.Code, today)
	depositAmt, betAmt := int64(0), int64(0)
	if ctx.Metric != nil {
		depositAmt = ctx.Metric.DepositAmount
		betAmt = ctx.Metric.BetAmount
	}
	return []types.RewardItem{{
		SchemaID:       int64(schema.Day),
		Amount:         schema.ExtraAmount,
		Remark:         fmt.Sprintf("checkin extra day=%d deposit=%d wagering=%d", schema.Day, depositAmt, betAmt),
		IdempotencyKey: key,
	}}, nil
}

// LookupDaySchema 根据活动配置和会员 VIP 信息，查找指定 day 的奖励配置
// 导出供 logic 层使用
func LookupDaySchema(cfg *types.CheckInConfig, day int, member *types.MemberInfo) *types.CheckInDaySchema {
	if cfg == nil {
		return nil
	}
	switch cfg.RewardMode {
	case types.CheckInRewardVipGroup:
		return calcVipGroupReward(cfg, day, member)
	default:
		return calcTieredReward(cfg, day)
	}
}

// calcTieredReward 阶梯模式奖励查找
func calcTieredReward(cfg *types.CheckInConfig, day int) *types.CheckInDaySchema {
	for i := range cfg.DaySchemas {
		if cfg.DaySchemas[i].Day == day {
			return &cfg.DaySchemas[i]
		}
	}
	return nil
}

// calcVipGroupReward VIP 分组模式奖励查找
func calcVipGroupReward(cfg *types.CheckInConfig, day int, member *types.MemberInfo) *types.CheckInDaySchema {
	for gi := range cfg.VipGroups {
		group := &cfg.VipGroups[gi]
		if !matchVipGroup(group.VipLevels, member) {
			continue
		}
		for si := range group.DaySchemas {
			if group.DaySchemas[si].Day == day {
				return &group.DaySchemas[si]
			}
		}
	}
	return nil
}

// matchVipGroup 会员 VIP 等级是否命中分组（比对 MemberLevel，即 member_vip_level.level）
func matchVipGroup(vipLevels []int64, member *types.MemberInfo) bool {
	if member == nil {
		return false
	}
	for _, level := range vipLevels {
		if level == member.MemberLevel {
			return true
		}
	}
	return false
}

// matchAnyVipGroup 会员是否命中任一分组
func matchAnyVipGroup(groups []types.CheckInVipGroup, member *types.MemberInfo) bool {
	for i := range groups {
		if matchVipGroup(groups[i].VipLevels, member) {
			return true
		}
	}
	return false
}
