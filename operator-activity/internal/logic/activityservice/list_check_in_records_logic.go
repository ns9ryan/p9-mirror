package activityservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
)

type ListCheckInRecordsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListCheckInRecordsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListCheckInRecordsLogic {
	return &ListCheckInRecordsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ListCheckInRecords 后台查询签到记录列表（直接调用 repository）
func (l *ListCheckInRecordsLogic) ListCheckInRecords(in *activitypb.ListCheckInRecordsReq) (*activitypb.ListCheckInRecordsResp, error) {
	if _, ok := ctxdata.OperatorClaimsFromCtx(l.ctx); !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	//if in.GetMemberId() <= 0 && in.StartDate == nil && in.EndDate == nil {
	//	return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	//}

	// 构建查询条件
	q := repository.CheckInRecordQuery{
		MemberID: in.GetMemberId(),
		Page:     int(in.GetPage()),
		PageSize: int(in.GetPageSize()),
	}
	if in.StartAt != nil {
		q.StartDate = time.Unix(in.GetStartAt(), 0)
	}
	if in.EndAt != nil {
		// end_at 精确到秒，+1s 作排他上界，兼容 signed_at 的亚秒精度
		q.EndExclusive = time.Unix(in.GetEndAt(), 0).Add(time.Second)
	}

	// 直接调用 repository
	repo := repository.New(l.svcCtx.DB, l.svcCtx.MemberRpc, l.svcCtx.DepositRpc, l.svcCtx.TurnoverRpc, l.svcCtx.Publisher)
	rows, total, err := repo.ListCheckInRecords(l.ctx, q)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	list := make([]*activitypb.CheckInRecordListItem, 0, len(rows))
	for _, row := range rows {
		list = append(list, toCheckInRecordListItem(row))
	}
	return &activitypb.ListCheckInRecordsResp{
		Total: int64(total),
		List:  list,
	}, nil
}

// toCheckInRecordListItem 将 repository.CheckInRecordModel 映射为 proto 列表项
func toCheckInRecordListItem(m *repository.CheckInRecordModel) *activitypb.CheckInRecordListItem {
	if m == nil {
		return nil
	}
	return &activitypb.CheckInRecordListItem{
		Id:                m.ID,
		MemberId:          m.MemberID,
		MemberCode:        m.MemberCode,
		CalendarDay:       m.CalendarDay,
		CycleRound:        int32(m.CycleRound),
		DayOfCycle:        int32(m.DayOfCycle),
		ConsecutiveStreak: int32(m.ConsecutiveStreak),
		SignedAt:          m.SignedAt.Unix(),
		CreatedAtSec:      m.CreatedAt.Unix(),
	}
}
