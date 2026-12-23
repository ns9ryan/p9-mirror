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

type UpdateMemberStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改会员状态
func NewUpdateMemberStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMemberStatusLogic {
	return &UpdateMemberStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateMemberStatusLogic) UpdateMemberStatus(req *types.UpdateMemberStatusReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.UpdateMemberStatusReq{}
	}
	_, err = l.svcCtx.MemberRpc.UpdateStatus(l.ctx, &memberpb.UpdateMemberStatusRequest{
		MemberId: req.MemberId,
		Status:   req.Status,
	})
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
