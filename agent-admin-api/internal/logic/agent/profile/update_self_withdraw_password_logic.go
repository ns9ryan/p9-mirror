// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package profile

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateSelfWithdrawPasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改本人提现密码
func NewUpdateSelfWithdrawPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateSelfWithdrawPasswordLogic {
	return &UpdateSelfWithdrawPasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateSelfWithdrawPasswordLogic) UpdateSelfWithdrawPassword(req *types.SelfUpdateWithdrawPasswordReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.SelfUpdateWithdrawPasswordReq{}
	}
	agentId := ctxdata.UserIDFromCtx(l.ctx)
	_, err = l.svcCtx.AgentRpc.UpdateWithdrawPassword(l.ctx, &agentpb.UpdateWithdrawPasswordReq{
		AgentId:  agentId,
		Password: req.Password,
	})
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
