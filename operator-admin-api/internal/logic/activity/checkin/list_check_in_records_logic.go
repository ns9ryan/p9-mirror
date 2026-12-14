// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package checkin

import (
	"context"

	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListCheckInRecordsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 签到记录列表
func NewListCheckInRecordsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListCheckInRecordsLogic {
	return &ListCheckInRecordsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListCheckInRecordsLogic) ListCheckInRecords(req *types.ListCheckInRecordsReq) (*types.ListCheckInRecordsResp, error) {
	pbReq := &activitypb.ListCheckInRecordsReq{
		Page:     req.Page,
		PageSize: req.PageSize,
	}
	if req.MemberId != nil {
		pbReq.MemberId = *req.MemberId
	}
	if req.StartAt != nil {
		pbReq.StartAt = req.StartAt
	}
	if req.EndAt != nil {
		pbReq.EndAt = req.EndAt
	}

	rpcResp, err := l.svcCtx.ActivityRpc.ListCheckInRecords(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}

	// 收集不重复的会员 ID，批量查询用户名
	memberIDs := make(map[int64]struct{}, len(rpcResp.GetList()))
	for _, item := range rpcResp.GetList() {
		if item != nil && item.GetMemberId() > 0 {
			memberIDs[item.GetMemberId()] = struct{}{}
		}
	}
	usernames := l.loadUsernames(memberIDs)

	list := make([]types.CheckInRecordListItem, 0, len(rpcResp.GetList()))
	for _, item := range rpcResp.GetList() {
		if item == nil {
			continue
		}
		list = append(list, types.CheckInRecordListItem{
			Id:                item.GetId(),
			MemberId:          item.GetMemberId(),
			MemberCode:        item.GetMemberCode(),
			Username:          usernames[item.GetMemberId()],
			CalendarDay:       item.GetCalendarDay(),
			CycleRound:        item.GetCycleRound(),
			DayOfCycle:        item.GetDayOfCycle(),
			ConsecutiveStreak: item.GetConsecutiveStreak(),
			SignedAtSec:       item.GetSignedAt(),
			CreatedAtSec:      item.GetCreatedAtSec(),
		})
	}
	return &types.ListCheckInRecordsResp{
		Total: rpcResp.GetTotal(),
		List:  list,
	}, nil
}

// loadUsernames 通过 CRM GetDetail 查询各会员的用户名（失败只记日志，返回空值）
func (l *ListCheckInRecordsLogic) loadUsernames(memberIDs map[int64]struct{}) map[int64]string {
	result := make(map[int64]string, len(memberIDs))
	for id := range memberIDs {
		resp, err := l.svcCtx.MemberRpc.GetDetail(l.ctx, &memberpb.GetMemberDetailRequest{
			MemberId: id,
		})
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[checkin] load username member=%d err=%v", id, err)
			continue
		}
		result[id] = resp.GetAccount()
	}
	return result
}
