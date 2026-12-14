package manage

import (
	"context"
	"time"

	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ParticipateActivityLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewParticipateActivityLogic 手动参与活动
func NewParticipateActivityLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ParticipateActivityLogic {
	return &ParticipateActivityLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ParticipateActivity 透传 RPC；参与时间/IP/指纹由下游从上下文与当前时间补齐
func (l *ParticipateActivityLogic) ParticipateActivity(req *types.ParticipateActivityReq) (*types.ParticipateActivityResp, error) {
	rpcResp, err := l.svcCtx.ActivityRpc.ParticipateActivity(l.ctx, &activitypb.ParticipateActivityReq{
		ActivityId:      req.ActivityId,
		MemberCode:      req.MemberCode,
		ParticipateTime: time.Now().Unix(),
	})
	if err != nil {
		return nil, err
	}
	return &types.ParticipateActivityResp{
		ActivityId: rpcResp.GetActivityId(),
		MemberCode: rpcResp.GetMemberCode(),
		ApplyAtSec: rpcResp.GetApplyAtSec(),
	}, nil
}
