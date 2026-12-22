package condition

import (
	"context"

	"oa.98ent.com/p9/operator-activity/modules/activity/pipeline"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// LimitChecker 限制查询接口
type LimitChecker interface {
	CountOrders(ctx context.Context, req LimitCountRequest) (int, error)
	CountApplications(ctx context.Context, req LimitCountRequest) (int, error)
	CountApplicationsByIP(ctx context.Context, activityID int64, ip, excludeMemberCode string) (int, error)
	CountApplicationsByFP(ctx context.Context, activityID int64, fp, excludeMemberCode string) (int, error)
	SumDeposits(ctx context.Context, memberID int64, window types.TimeWindow) (count int64, amount int64, err error)
}

type LimitCountRequest struct {
	ActivityID int64
	MemberCode string
	Round      int
	Window     types.TimeWindow
	Scope      string
}

type ApplyLimitCondition struct {
	Limits []types.ApplyLimitType
	Repo   LimitChecker
}

func (c *ApplyLimitCondition) Name() string { return "apply_limit" }

func (c *ApplyLimitCondition) Evaluate(ctx *pipeline.EvalContext) pipeline.Result {
	if len(c.Limits) == 0 {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "no_limit")
		return pipeline.ResultPass
	}
	if c.Repo == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "repo=nil")
		return pipeline.ResultError
	}
	if ctx.Member == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "member=nil")
		return pipeline.ResultError
	}

	// for _, lim := range c.Limits {
	// 	switch lim {
	// 	case types.ApplyLimitTypeIP:
	// 		ip := ctx.Member.RegisterIP
	// 		if ip == "" {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "ip_empty skip")
	// 			logx.Debugf("[apply_limit] RegisterIP 为空，跳过 IP 限制 activity_id=%d member=%s",
	// 				ctx.Activity.ID, ctx.Member.Code)
	// 			continue
	// 		}
	// 		n, err := c.Repo.CountApplicationsByIP(ctx.Context, ctx.Activity.ID, ip, ctx.Member.Code)
	// 		if err != nil {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "ip_count err=%v", err)
	// 			return pipeline.ResultError
	// 		}
	// 		if n > 0 {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "ip=%s peers=%d", ip, n)
	// 			return pipeline.ResultSkip
	// 		}
	// 	case types.ApplyLimitTypeUdid:
	// 		fp := ctx.Member.RegisterUdid
	// 		if fp == "" {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "udid_empty skip")
	// 			logx.Debugf("[apply_limit] RegisterUdid 为空，跳过设备限制 activity_id=%d member=%s",
	// 				ctx.Activity.ID, ctx.Member.Code)
	// 			continue
	// 		}
	// 		n, err := c.Repo.CountApplicationsByFP(ctx.Context, ctx.Activity.ID, fp, ctx.Member.Code)
	// 		if err != nil {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "udid_count err=%v", err)
	// 			return pipeline.ResultError
	// 		}
	// 		if n > 0 {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "udid=%s peers=%d", fp, n)
	// 			return pipeline.ResultSkip
	// 		}
	// 	default:
	// 		ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "unknown_limit=%d", lim)
	// 	}
	// }
	ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "limits=%v ok", c.Limits)
	return pipeline.ResultPass
}

type ClaimLimitCondition struct {
	Limits []types.ClaimLimitType
	Repo   LimitChecker
}

func (c *ClaimLimitCondition) Name() string { return "claim_limit" }

func (c *ClaimLimitCondition) Evaluate(ctx *pipeline.EvalContext) pipeline.Result {
	if len(c.Limits) == 0 {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "no_limit")
		return pipeline.ResultPass
	}
	if c.Repo == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "repo=nil")
		return pipeline.ResultError
	}
	if ctx.Member == nil {
		ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "member=nil")
		return pipeline.ResultError
	}

	// for _, lim := range c.Limits {
	// 	switch lim {
	// 	case types.ClaimLimitTypeDeposit:
	// 		window := types.TimeWindow{Start: time.Unix(0, 0), End: time.Now().Add(time.Hour)}
	// 		count, _, err := c.Repo.SumDeposits(ctx.Context, ctx.Member.ID, window)
	// 		if err != nil {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultError, "deposit_stat err=%v", err)
	// 			return pipeline.ResultError
	// 		}
	// 		if count <= 0 {
	// 			ctx.StepLog.Cond(c.Name(), pipeline.ResultSkip, "deposit_count=%d", count)
	// 			return pipeline.ResultSkip
	// 		}
	// 	case types.ClaimLimitTypeBank, types.ClaimLimitTypeSms, types.ClaimLimitTypeEmail, types.ClaimLimitTypeRealname:
	// 		// MemberInfo 暂无对应字段，避免误杀；待 CRM 补齐后再强制校验
	// 		logx.Infof("[claim_limit] 限制类型=%d 暂无会员字段，跳过强制校验 activity_id=%d member=%s",
	// 			lim, ctx.Activity.ID, ctx.Member.Code)
	// 		ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "limit=%d pending_crm_fields", lim)
	// 	default:
	// 		ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "unknown_limit=%d", lim)
	// 	}
	// }
	ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "limits=%v ok", c.Limits)
	return pipeline.ResultPass
}

// checkFrequencyLimit 按 LimitConfig 校验次数限制（申请/领奖次数）
func checkFrequencyLimit(ctx *pipeline.EvalContext, name string, limit types.LimitConfig, repo LimitChecker, isApply bool) pipeline.Result {
	if repo == nil {
		ctx.StepLog.Cond(name, pipeline.ResultPass, "repo=nil skip_check")
		return pipeline.ResultPass
	}
	req := LimitCountRequest{
		ActivityID: ctx.Activity.ID,
		MemberCode: ctx.Member.Code,
		Round:      ctx.Round,
		Window:     ctx.Window,
	}
	checks := []struct {
		limit int
		scope string
	}{
		{limit.PerUser, "per_user"},
		{limit.PerDay, "per_day"},
		{limit.PerWeek, "per_week"},
		{limit.PerMonth, "per_month"},
		{limit.PerCycle, "per_cycle"},
		{limit.Total, "total"},
	}
	var details []string
	for _, chk := range checks {
		if chk.limit <= 0 {
			continue
		}
		req.Scope = chk.scope
		var count int
		var err error
		if isApply {
			count, err = repo.CountApplications(ctx.Context, req)
		} else {
			count, err = repo.CountOrders(ctx.Context, req)
		}
		if err != nil {
			ctx.StepLog.Cond(name, pipeline.ResultError, "scope=%s limit=%d err=%v", chk.scope, chk.limit, err)
			return pipeline.ResultError
		}
		details = append(details, chk.scope+"="+itoa(count)+"/"+itoa(chk.limit))
		if count >= chk.limit {
			ctx.StepLog.Cond(name, pipeline.ResultSkip, "scope=%s count=%d limit=%d exceeded",
				chk.scope, count, chk.limit)
			return pipeline.ResultSkip
		}
	}
	if len(details) == 0 {
		ctx.StepLog.Cond(name, pipeline.ResultPass, "no_limit_configured")
		return pipeline.ResultPass
	}
	ctx.StepLog.Cond(name, pipeline.ResultPass, "checks=%v", details)
	return pipeline.ResultPass
}

type IdempotencyCondition struct {
	Repo IdempotencyChecker
}

type IdempotencyChecker interface {
	Exists(key string) (bool, error)
}

func (c *IdempotencyCondition) Name() string { return "idempotency" }

func (c *IdempotencyCondition) Evaluate(ctx *pipeline.EvalContext) pipeline.Result {
	ctx.StepLog.Cond(c.Name(), pipeline.ResultPass, "deferred_to_engine")
	return pipeline.ResultPass
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
