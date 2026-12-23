// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ResetLoginPasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewResetLoginPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ResetLoginPasswordLogic {
	return &ResetLoginPasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ResetLoginPasswordLogic) ResetLoginPassword(req *types.ResetMemberLoginPasswordRequest) (*types.ResetMemberLoginPasswordResponse, error) {
	resp, err := l.svcCtx.MemberRpc.ResetLoginPassword(l.ctx, &memberpb.ResetMemberLoginPasswordRequest{
		MemberId: req.MemberId,
	})
	if err != nil {
		return nil, err
	}
	return &types.ResetMemberLoginPasswordResponse{Password: resp.GetPassword()}, nil
}
