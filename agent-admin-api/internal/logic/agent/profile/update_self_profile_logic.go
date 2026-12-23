// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package profile

import (
	"context"

	agentconv "oa.98ent.com/p9/agent-admin-api/internal/logic/agent"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateSelfProfileLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改本人资料
func NewUpdateSelfProfileLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateSelfProfileLogic {
	return &UpdateSelfProfileLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateSelfProfileLogic) UpdateSelfProfile(req *types.SelfUpdateAgentProfileReq) (resp *types.AgentProfile, err error) {
	if req == nil {
		req = &types.SelfUpdateAgentProfileReq{}
	}
	agentId := ctxdata.UserIDFromCtx(l.ctx)
	rpcResp, err := l.svcCtx.AgentRpc.UpdateAgentProfile(l.ctx, &agentpb.UpdateAgentProfileReq{
		AgentId:      agentId,
		FieldType:    req.FieldType,
		Realname:     req.Realname,
		Telegram:     req.Telegram,
		Facebook:     req.Facebook,
		Whatsapp:     req.Whatsapp,
		Mobile:       req.Mobile,
		Nickname:     req.Nickname,
		IdDocumentNo: req.IdDocumentNo,
		Zalo:         req.Zalo,
		Twitter:      req.Twitter,
		Line:         req.Line,
		Email:        req.Email,
	})
	if err != nil {
		return nil, err
	}
	return agentconv.AgentProfileFromPB(rpcResp), nil
}
