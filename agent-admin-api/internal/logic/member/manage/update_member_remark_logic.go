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

type UpdateMemberRemarkLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改会员备注
func NewUpdateMemberRemarkLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMemberRemarkLogic {
	return &UpdateMemberRemarkLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateMemberRemarkLogic) UpdateMemberRemark(req *types.UpdateMemberRemarkReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.UpdateMemberRemarkReq{}
	}
	_, err = l.svcCtx.MemberRpc.UpdateRemark(l.ctx, &memberpb.UpdateMemberRemarkRequest{
		MemberId: req.MemberId,
		Remark:   req.Remark,
	})
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
