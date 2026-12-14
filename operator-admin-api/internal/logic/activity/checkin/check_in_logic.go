// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package checkin

import (
	"context"
	"oa.98ent.com/p9/operator-admin-api/internal/constants"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckInLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 后台代会员签到
func NewCheckInLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckInLogic {
	return &CheckInLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CheckInLogic) CheckIn(req *types.CheckInReq) (resp *types.CheckInResp, err error) {
	// 1. 通过 member_id 查询会员，确认会员存在
	memberResp, err := l.svcCtx.MemberRpc.GetDetail(l.ctx, &memberpb.GetMemberDetailRequest{
		MemberId: req.MemberId,
	})
	if err != nil {
		return nil, err
	}
	if memberResp.GetId() == 0 {
		return nil, xerr.BadRequest("member.notFound")
	}

	// 2. 调用活动 RPC 执行签到
	pbReq := &activitypb.CheckInReq{
		MemberId:   memberResp.GetId(),
		ClientType: constants.ClientTypePCWeb,
	}

	rpcResp, err := l.svcCtx.ActivityRpc.CheckIn(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}

	return &types.CheckInResp{
		Success:    rpcResp.GetSuccess(),
		DayOfCycle: rpcResp.GetDayOfCycle(),
		CycleRound: rpcResp.GetCycleRound(),
	}, nil
}
