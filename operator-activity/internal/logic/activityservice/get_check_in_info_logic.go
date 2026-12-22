package activityservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin/checkin"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/crm"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
)

type GetCheckInInfoLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetCheckInInfoLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetCheckInInfoLogic {
	return &GetCheckInInfoLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetCheckInInfo 查询会员当前签到状态（前端展示用）
func (l *GetCheckInInfoLogic) GetCheckInInfo(in *activitypb.GetCheckInInfoReq) (*activitypb.CheckInInfo, error) {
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

	// 自动识别当前进行中的签到活动
	activity, cfg, err := loadOngoingCheckInActivity(ctx, repo)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	member, err := crmServ.LoadMember(ctx, in.GetMemberId())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	// 计算当前周期（只读，不写 DB）
	now := time.Now()
	tz := checkin.LoadTimeZone(ctx, crmServ)
	cycleResult, _ := determineCycleDay(l.ctx, repo, cfg, activity, member.Code, now, tz, dayDurSec)
	// 忽略错误：仅供展示，cycle=1/day=1 兜底即可

	// 加载当前周期内的签到记录
	records, err := repo.ListCheckInRecordsByRound(l.ctx, activity.ID, member.Code, cycleResult.CycleRound)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	today := checkin.CalendarDay(now, tz, dayDurSec)
	dayMap := buildDayToRecordMap(records)
	orderStatusMap := loadOrderStatuses(l.ctx, repo, records)

	dayRecords := buildDayRecords(cfg, member, dayMap, orderStatusMap)
	streak, cumulative := extractStats(records)
	todayChecked := false
	for _, r := range records {
		if r.CalendarDay == today {
			todayChecked = true
			break
		}
	}

	resp := &activitypb.CheckInInfo{
		CycleRound:        int32(cycleResult.CycleRound),
		CycleDays:         int32(cfg.CycleDays),
		CheckInMode:       int32(cfg.Mode),
		ConsecutiveStreak: streak,
		CumulativeCount:   cumulative,
		DayRecords:        dayRecords,
		TodayChecked:      todayChecked,
	}
	if cfg.ForceResetDay > 0 {
		_, windowEnd := checkin.MonthlyResetWindow(now, cfg.ForceResetDay, tz)
		resp.NextResetAt = windowEnd.Unix()
	}
	return resp, nil
}

// loadOrderStatuses 批量查询签到记录关联的订单状态（循环单查，每周期≤100条）
func loadOrderStatuses(ctx context.Context, repo *repository.Repository, records []*repository.CheckInRecordModel) map[string]int32 {
	m := make(map[string]int32)
	for _, r := range records {
		if r.OrderNo == "" {
			continue
		}
		if _, ok := m[r.OrderNo]; ok {
			continue
		}
		o, err := repo.GetOrderByOrderNo(ctx, r.OrderNo)
		if err == nil && o != nil {
			m[r.OrderNo] = int32(o.Status)
		}
	}
	return m
}

// buildDayToRecordMap 构建 dayOfCycle → record 映射
func buildDayToRecordMap(records []*repository.CheckInRecordModel) map[int]*repository.CheckInRecordModel {
	m := make(map[int]*repository.CheckInRecordModel, len(records))
	for _, r := range records {
		m[r.DayOfCycle] = r
	}
	return m
}

// extractStats 从签到记录提取最大连续天数和累计次数
func extractStats(records []*repository.CheckInRecordModel) (streak, cumulative int32) {
	if len(records) > 0 && cumulative == 0 {
		cumulative = int32(len(records)) // 连续模式 CumulativeCount 为 0，以记录数兜底
	}
	for _, r := range records {
		if int32(r.ConsecutiveStreak) > streak {
			streak = int32(r.ConsecutiveStreak)
		}
		if int32(r.CumulativeCount) > cumulative {
			cumulative = int32(r.CumulativeCount)
		}
	}
	return
}

// buildDayRecords 构建 CycleDays 条展示日记录（包含未签到日）
func buildDayRecords(
	cfg *types.CheckInConfig,
	member *types.MemberInfo,
	dayMap map[int]*repository.CheckInRecordModel,
	orderStatusMap map[string]int32,
) []*activitypb.CheckInDayRecord {
	records := make([]*activitypb.CheckInDayRecord, 0, cfg.CycleDays)
	for day := 1; day <= cfg.CycleDays; day++ {
		dr := buildOneDayRecord(cfg, member, day, dayMap[day], orderStatusMap)
		records = append(records, dr)
	}
	return records
}

// buildOneDayRecord 构建单天展示记录
func buildOneDayRecord(
	cfg *types.CheckInConfig,
	member *types.MemberInfo,
	day int,
	rec *repository.CheckInRecordModel,
	orderStatusMap map[string]int32,
) *activitypb.CheckInDayRecord {
	schema := checkin.LookupDaySchema(cfg, day, member)
	dr := &activitypb.CheckInDayRecord{Day: int32(day)}
	if schema != nil {
		dr.RewardAmount = schema.Amount
		dr.ExtraAmount = schema.ExtraAmount
	}
	if rec == nil {
		return dr
	}
	dr.Checked = true
	dr.CheckedAt = rec.CreatedAt.UnixMilli()
	if rec.OrderNo != "" {
		dr.OrderStatus = orderStatusMap[rec.OrderNo]
	}
	// extra_claimable: 有额外奖励配置 + 尚无订单（order_no 为空代表条件未满足或未建单）
	if schema != nil && schema.ExtraAmount > 0 && rec.OrderNo == "" {
		dr.ExtraClaimable = true
	}
	return dr
}
