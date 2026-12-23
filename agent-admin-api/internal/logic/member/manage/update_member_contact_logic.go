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

type UpdateMemberContactLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改会员联系资料
func NewUpdateMemberContactLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMemberContactLogic {
	return &UpdateMemberContactLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateMemberContactLogic) UpdateMemberContact(req *types.UpdateMemberContactReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.UpdateMemberContactReq{}
	}
	pbReq := &memberpb.UpdateMemberContactRequest{
		MemberId: req.MemberId,
	}
	if req.AvatarId > 0 {
		pbReq.AvatarId = &req.AvatarId
	}
	if req.AvatarFrameId > 0 {
		pbReq.AvatarFrameId = &req.AvatarFrameId
	}
	if req.Nickname != "" {
		pbReq.Nickname = &req.Nickname
	}
	if req.RealName != "" {
		pbReq.RealName = &req.RealName
	}
	if req.Phone != "" {
		pbReq.Phone = &req.Phone
	}
	if req.Email != "" {
		pbReq.Email = &req.Email
	}
	if req.PhoneVerification != nil {
		pbReq.PhoneVerification = contactBindingCodeProof(req.PhoneVerification)
	}
	if req.EmailVerification != nil {
		pbReq.EmailVerification = contactBindingCodeProof(req.EmailVerification)
	}
	_, err = l.svcCtx.MemberRpc.UpdateContact(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}

func contactBindingCodeProof(proof *types.ContactBindingCodeProof) *memberpb.ContactBindingCodeProof {
	if proof == nil {
		return nil
	}
	return &memberpb.ContactBindingCodeProof{
		RecordId:         proof.RecordId,
		VerificationCode: proof.VerificationCode,
	}
}
