package activityservicelogic

import (
	"context"
	"fmt"
	"time"

	"oa.98ent.com/p9/common/audit"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/perr"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin/checkin"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/crm"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
)

type CheckInLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCheckInLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckInLogic {
	return &CheckInLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// cycleDayResult 周期计算结果
type cycleDayResult struct {
	CycleRound        int
	DayOfCycle        int
	ConsecutiveStreak int
	CumulativeCount   int
}

// CheckIn 会员签到：校验 → 加锁 → 写记录 → 发 Kafka
// 奖励由引擎消费 OperatorActivityCheckIn 消息后异步建单派发
func (l *CheckInLogic) CheckIn(in *activitypb.CheckInReq) (resp *activitypb.CheckInResp, err error) {
	var snapshots audit.Snapshots
	var auditErr error
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "activity.checkin", &auditErr, func(result error) audit.Operation {
		operation := snapshots.Operation(audit.TargetMember, result)
		if err == nil && !resp.GetSuccess() {
			operation.FailReason = "今日已签到"
		}
		return operation
	})()
	defer func() {
		auditErr = err
		if err == nil && !resp.GetSuccess() {
			auditErr = fmt.Errorf("already checked in")
		}
	}()

	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	if in.GetMemberId() <= 0 {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	ctx := ctxdata.WithClaims(l.ctx, claims)
	repo := repository.New(l.svcCtx.DB, l.svcCtx.MemberRpc, l.svcCtx.DepositRpc, l.svcCtx.TurnoverRpc, l.svcCtx.Publisher)
	crmServ := crm.NewCrmServ(l.svcCtx)
	dayDurSec := l.svcCtx.CheckInDayDurSec()

	// 自动识别当前进行中的签到活动（无需客户端传 activity_id）
	activity, cfg, err := loadOngoingCheckInActivity(ctx, repo)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	member, err := crmServ.LoadMember(ctx, in.GetMemberId())
	if err != nil {
		return nil, xerr.RpcErr(perr.Classify(fmt.Errorf("checkin: load member %d: %w", in.GetMemberId(), err)))
	}

	snapshots.TargetID = member.Code
	if err := checkMemberScope(cfg, activity, member); err != nil {
		return nil, xerr.RpcErr(err)
	}

	now := time.Now()
	tz := checkin.LoadTimeZone(ctx, crmServ)
	today := checkin.CalendarDay(now, tz, dayDurSec)

	// 乐观检查（无锁，依赖 DB 唯一约束兜底）
	exists, err := repo.ExistsCheckInRecord(ctx, activity.ID, member.Code, today)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	if exists {
		return &activitypb.CheckInResp{Success: false}, nil
	}

	result, err := determineCycleDay(ctx, repo, cfg, activity, member.Code, now, tz, dayDurSec)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	record := buildCheckinRecord(member, activity.ID, today, now, result)
	if err := repo.SaveCheckInRecord(ctx, record); err != nil {
		if perr.IsDuplicate(err) {
			return &activitypb.CheckInResp{Success: false}, nil
		}
		return nil, xerr.RpcErr(err)
	}

	publishCheckInAsync(ctx, member, in, activity.ID, today, result, repo)

	snapshots.After = map[string]any{"activityId": activity.ID, "dayOfCycle": result.DayOfCycle, "cycleRound": result.CycleRound}
	return &activitypb.CheckInResp{
		Success:    true,
		DayOfCycle: int32(result.DayOfCycle),
		CycleRound: int32(result.CycleRound),
	}, nil
}

// loadOngoingCheckInActivity 加载当前进行中的签到活动（自动识别，无需客户端指定 ID）
func loadOngoingCheckInActivity(ctx context.Context, repo *repository.Repository) (*types.Activity, *types.CheckInConfig, error) {
	activities, err := repo.LoadOngoingActivities(ctx, types.ActivityTypeCheckIn)
	if err != nil {
		return nil, nil, err
	}
	if len(activities) == 0 {
		return nil, nil, xerr.NotFound(i18n.NotFound)
	}
	// 同时只能有一个进行中的签到活动，取第一个
	activity := activities[0]
	if len(activities) > 1 {
		logx.Infof("[checkin] multiple ongoing activities found, using first: %d", activity.ID)
	}
	cfg := activity.Settings.CheckIn
	if cfg == nil {
		return nil, nil, perr.Permanentf("checkin: activity %d missing config", activity.ID)
	}
	return activity, cfg, nil
}

// checkMemberScope 校验参与条件（member_scope=2 时仅限活动有效期内注册的会员）
func checkMemberScope(cfg *types.CheckInConfig, activity *types.Activity, member *types.MemberInfo) error {
	if cfg.MemberScope != types.CheckInScopeNewbie {
		return nil
	}
	if activity.OpenAt == nil || member.RegisteredAt.IsZero() {
		return nil // 信息不完整时放行（RegisteredAt 由 CRM 补充）
	}
	if member.RegisteredAt.Before(*activity.OpenAt) {
		return perr.Permanent(xerr.BadRequest(i18n.CheckInNotNewbie))
	}
	return nil
}

// determineCycleDay 按签到模式计算本次签到是第几轮第几天
func determineCycleDay(ctx context.Context, repo *repository.Repository, cfg *types.CheckInConfig, activity *types.Activity, memberCode string, now time.Time, tz *time.Location, dayDurSec int64) (cycleDayResult, error) {
	switch cfg.Mode {
	case types.CheckInCumulative:
		return calcCumulativeCycleDay(ctx, repo, cfg, activity, memberCode, now, tz, dayDurSec)
	default:
		return calcConsecutiveCycleDay(ctx, repo, cfg, activity, memberCode, now, tz, dayDurSec)
	}
}

// calcConsecutiveCycleDay 连续签到模式：中断超过1天即开新周期
func calcConsecutiveCycleDay(ctx context.Context, repo *repository.Repository, cfg *types.CheckInConfig, activity *types.Activity, memberCode string, now time.Time, tz *time.Location, dayDurSec int64) (cycleDayResult, error) {
	last, err := repo.GetLatestCheckInRecord(ctx, activity.ID, memberCode)
	if err != nil {
		return cycleDayResult{}, err
	}
	if last == nil {
		return cycleDayResult{CycleRound: 1, DayOfCycle: 1, ConsecutiveStreak: 1}, nil
	}

	today := checkin.CalendarDay(now, tz, dayDurSec)
	if !checkin.IsPreviousDay(last.CalendarDay, today, tz, dayDurSec) {
		// 不连续：开新周期
		return cycleDayResult{CycleRound: last.CycleRound + 1, DayOfCycle: 1, ConsecutiveStreak: 1}, nil
	}

	nextDay := last.DayOfCycle + 1
	nextStreak := last.ConsecutiveStreak + 1
	if nextDay > cfg.CycleDays {
		// 本周期满，开新周期
		return cycleDayResult{CycleRound: last.CycleRound + 1, DayOfCycle: 1, ConsecutiveStreak: 1}, nil
	}
	return cycleDayResult{
		CycleRound:        last.CycleRound,
		DayOfCycle:        nextDay,
		ConsecutiveStreak: nextStreak,
	}, nil
}

// calcCumulativeCycleDay 累计签到模式：同周期内可间断累计
// ForceResetDay>0 且自然日模式 → 周期边界 = 日历月（月度强制重置）
// 其余（ForceResetDay=0 或测试压缩日模式）→ 周期边界 = 完成 CycleDays 次签到
func calcCumulativeCycleDay(ctx context.Context, repo *repository.Repository, cfg *types.CheckInConfig, activity *types.Activity, memberCode string, now time.Time, tz *time.Location, dayDurSec int64) (cycleDayResult, error) {
	if cfg.ForceResetDay > 0 && checkin.DayDuration(dayDurSec) == 24*time.Hour {
		openAt := now // 防 nil 兜底
		if activity.OpenAt != nil {
			openAt = *activity.OpenAt
		}
		return calcCumulativeByMonthlyWindow(ctx, repo, cfg, activity, memberCode, openAt, now, tz)
	}
	return calcCumulativeByCompletion(ctx, repo, cfg, activity, memberCode)
}

// calcCumulativeByCompletion 按完成次数推进周期（无重置日）
// 周期边界 = 会员完成 CycleDays 次签到；未满则一直停留在本轮（间断可累计）
func calcCumulativeByCompletion(ctx context.Context, repo *repository.Repository, cfg *types.CheckInConfig, activity *types.Activity, memberCode string) (cycleDayResult, error) {
	last, err := repo.GetLatestCheckInRecord(ctx, activity.ID, memberCode)
	if err != nil {
		return cycleDayResult{}, err
	}
	if last == nil {
		// 首次签到：第 1 轮第 1 天
		return cycleDayResult{CycleRound: 1, DayOfCycle: 1, CumulativeCount: 1}, nil
	}
	// 上一条记录已签满本轮 → 开新轮
	if last.CumulativeCount >= cfg.CycleDays {
		if activity.CycleMode == types.CycleNone {
			return cycleDayResult{}, xerr.BadRequest(i18n.CheckInCycleCompleted)
		}
		return cycleDayResult{
			CycleRound:      last.CycleRound + 1,
			DayOfCycle:      1,
			CumulativeCount: 1,
		}, nil
	}
	// 本轮继续累计
	next := last.CumulativeCount + 1
	return cycleDayResult{
		CycleRound:      last.CycleRound,
		DayOfCycle:      next,
		CumulativeCount: next,
	}, nil
}

// calcCumulativeByMonthlyWindow 月度重置累计（ForceResetDay>0 且自然日模式）
// 跨月度窗口即强制归零开新轮，轮次 = 自 openAt 起第几个月度窗口（窗口序号），
// 且保证相对 last.CycleRound 单调递增（同月多轮后跨月的场景）
func calcCumulativeByMonthlyWindow(ctx context.Context, repo *repository.Repository, cfg *types.CheckInConfig, activity *types.Activity, memberCode string, openAt, now time.Time, tz *time.Location) (cycleDayResult, error) {
	windowStart, _ := checkin.MonthlyResetWindow(now, cfg.ForceResetDay, tz)

	last, err := repo.GetLatestCheckInRecord(ctx, activity.ID, memberCode)
	if err != nil {
		return cycleDayResult{}, err
	}

	// 跨月（或首次签到）：按窗口序号开新轮
	if last == nil || last.CreatedAt.Before(windowStart) {
		round := checkin.MonthlyWindowIndex(openAt, windowStart, cfg.ForceResetDay, tz)
		if last != nil && round <= last.CycleRound {
			round = last.CycleRound + 1 // 同月多轮后跨月：保证轮次单调
		}
		return cycleDayResult{CycleRound: round, DayOfCycle: 1, CumulativeCount: 1}, nil
	}

	// 同月窗口内：记录驱动累计
	if last.CumulativeCount >= cfg.CycleDays {
		if activity.CycleMode == types.CycleNone {
			return cycleDayResult{}, xerr.BadRequest(i18n.CheckInCycleCompleted)
		}
		// 同月内签满一轮（CycleDays < 月天数时同月开下一轮）
		return cycleDayResult{
			CycleRound:      last.CycleRound + 1,
			DayOfCycle:      1,
			CumulativeCount: 1,
		}, nil
	}
	next := last.CumulativeCount + 1
	return cycleDayResult{
		CycleRound:      last.CycleRound,
		DayOfCycle:      next,
		CumulativeCount: next,
	}, nil
}

// buildCheckinRecord 构建待写入的签到记录 DTO
func buildCheckinRecord(member *types.MemberInfo, activityID int64, today string, signedAt time.Time, result cycleDayResult) *repository.CheckInRecordModel {
	return &repository.CheckInRecordModel{
		OperatorCode:      member.OperatorCode,
		ActivityID:        activityID,
		MemberCode:        member.Code,
		MemberID:          member.ID,
		AgentID:           member.AgentID,
		CalendarDay:       today,
		SignedAt:          signedAt,
		CycleRound:        result.CycleRound,
		DayOfCycle:        result.DayOfCycle,
		ConsecutiveStreak: result.ConsecutiveStreak,
		CumulativeCount:   result.CumulativeCount,
		Status:            2, // 已签到，奖励条件待引擎判定
	}
}

// publishCheckInAsync 异步发布签到 Kafka 事件（失败只记日志，不影响 RPC 响应）
// 注意：Payload 不包含 ActivityID，引擎会加载所有进行中的签到活动并遍历处理
func publishCheckInAsync(ctx context.Context, member *types.MemberInfo, req *activitypb.CheckInReq, activityID int64, today string, result cycleDayResult, repo *repository.Repository) {
	payload := &types.CheckInPayload{
		OperatorCode: member.OperatorCode,
		MemberID:     req.GetMemberId(),
		CycleRound:   result.CycleRound,
		DayOfCycle:   result.DayOfCycle,
		CalendarDay:  today,
		ClientType:   int(req.GetClientType()),
		Timestamp:    time.Now().UnixMilli(),
	}
	if err := repo.PublishCheckInEvent(ctx, payload); err != nil {
		logx.Errorf("[checkin] publish event activity=%d member=%d err=%v", activityID, req.GetMemberId(), err)
	}
}
