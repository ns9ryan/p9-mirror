// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckMemberAccountLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 检查会员账号是否已存在
func NewCheckMemberAccountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckMemberAccountLogic {
	return &CheckMemberAccountLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CheckMemberAccountLogic) CheckMemberAccount(req *types.CheckMemberAccountReq) (resp *types.CheckMemberAccountResp, err error) {
	if req == nil {
		req = &types.CheckMemberAccountReq{}
	}
	rpcResp, err := l.svcCtx.MemberRpc.CheckMemberAccount(l.ctx, &memberpb.CheckMemberAccountReq{
		Account: req.Account,
	})
	if err != nil {
		return nil, err
	}
	return &types.CheckMemberAccountResp{
		Exists: rpcResp.GetExists(),
	}, nil
}
