// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package profile

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateSelfLoginPasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改本人登录密码
func NewUpdateSelfLoginPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateSelfLoginPasswordLogic {
	return &UpdateSelfLoginPasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateSelfLoginPasswordLogic) UpdateSelfLoginPassword(req *types.SelfUpdateLoginPasswordReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.SelfUpdateLoginPasswordReq{}
	}
	_, err = l.svcCtx.AgentRpc.UpdateLoginPassword(l.ctx, &agentpb.UpdateLoginPasswordReq{
		OldPassword: req.OldPassword,
		NewPassword: req.Password,
	})
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
