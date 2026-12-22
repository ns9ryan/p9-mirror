package checkin

import (
	"context"
	"fmt"
	"time"

	"oa.98ent.com/p9/operator-activity/modules/activity/perr"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// CrmLookup CRM 信息查询
type CrmLookup interface {
	LoadMember(ctx context.Context, memberID int64) (*types.MemberInfo, error)
	LoadOpBaseInfo(ctx context.Context) (*types.OpBaseInfo, error)
}

// CheckInStore 签到业务存储接口（由 *repository.Repository 实现）
type CheckInStore interface {
	GetActivity(ctx context.Context, activityID int64) (*types.Activity, error)
	ExistsCheckInRecord(ctx context.Context, activityID int64, memberCode, calendarDay string) (bool, error)
	GetLatestCheckInRecord(ctx context.Context, activityID int64, memberCode string) (*repository.CheckInRecordModel, error)
	GetCheckInRecordByDay(ctx context.Context, activityID int64, memberCode, calendarDay string) (*repository.CheckInRecordModel, error)
	CountCheckInRecordsInWindow(ctx context.Context, activityID int64, memberCode string, windowStart, windowEnd time.Time) (int, error)
	SaveCheckInRecord(ctx context.Context, m *repository.CheckInRecordModel) error
	ListCheckInRecordsByRound(ctx context.Context, activityID int64, memberCode string, cycleRound int) ([]*repository.CheckInRecordModel, error)
	ListCheckInRecords(ctx context.Context, q repository.CheckInRecordQuery) ([]*repository.CheckInRecordModel, int, error)
	GetOrderByOrderNo(ctx context.Context, orderNo string) (*types.ActivityOrder, error)
	SumDeposits(ctx context.Context, memberID int64, window types.TimeWindow) (int64, int64, error)
	SumBets(ctx context.Context, memberID int64, window types.TimeWindow) (int64, error)
	PublishCheckInEvent(ctx context.Context, payload *types.CheckInPayload) error
}

// Options 签到 Service 配置（仅引擎路径使用）
type Options struct {
	CrmServ      CrmLookup            // CRM 查询
	Store        CheckInStore         // 存储
	Deps         *plugin.StrategyDeps // 引擎策略依赖（Audit/Payout/Conditions 复用）
	DayDurSec    int64                // 静态默认值（0=自然日）；若同时设置 DayDurSecFn，优先用 Fn
	DayDurSecFn  func() int64         // 动态读取"一天时长"的函数（dev 模式下支持 Redis 实时调整）
}

// Service 签到活动引擎服务（仅用于 Kafka 消费路径）
type Service struct {
	crmServ      CrmLookup
	store        CheckInStore
	deps         *plugin.StrategyDeps
	getDayDurSec func() int64
}

func newService(opts Options) *Service {
	fn := opts.DayDurSecFn
	if fn == nil {
		static := opts.DayDurSec
		fn = func() int64 { return static }
	}
	return &Service{
		crmServ:      opts.CrmServ,
		store:        opts.Store,
		deps:         opts.Deps,
		getDayDurSec: fn,
	}
}

// Process 签到事件预处理：校验 → 加载会员 → 回填 OperatorCode
func (s *Service) Process(ctx context.Context, evt *Event) (*Event, *types.MemberInfo, error) {
	if evt == nil {
		return nil, nil, nil
	}
	memberInfo, err := s.crmServ.LoadMember(ctx, evt.MemberID)
	if err != nil {
		return nil, nil, perr.Classify(fmt.Errorf("checkin: load member %d: %w", evt.MemberID, err))
	}
	evt.OperatorCode = memberInfo.OperatorCode
	return evt, memberInfo, nil
}
