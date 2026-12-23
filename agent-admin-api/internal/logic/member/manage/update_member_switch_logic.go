// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateMemberSwitchLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改会员功能开关
func NewUpdateMemberSwitchLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMemberSwitchLogic {
	return &UpdateMemberSwitchLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateMemberSwitchLogic) UpdateMemberSwitch(req *types.UpdateMemberSwitchReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.UpdateMemberSwitchReq{}
	}
	pbReq := &memberpb.UpdateMemberSwitchRequest{
		MemberId: req.MemberId,
		Disabled: &req.Disabled,
	}
	switch req.SwitchType {
	case 1:
		_, err = l.svcCtx.MemberRpc.UpdateChat(l.ctx, pbReq)
	case 2:
		_, err = l.svcCtx.MemberRpc.UpdateBetting(l.ctx, pbReq)
	case 3:
		_, err = l.svcCtx.MemberRpc.UpdateWithdrawal(l.ctx, pbReq)
	default:
		return nil, fmt.Errorf("invalid switch_type: %d", req.SwitchType)
	}
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
