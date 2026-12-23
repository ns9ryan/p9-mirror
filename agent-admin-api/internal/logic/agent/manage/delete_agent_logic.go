// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/xerr"
)

type DeleteAgentLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 软删除代理
func NewDeleteAgentLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteAgentLogic {
	return &DeleteAgentLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DeleteAgentLogic) DeleteAgent(req *types.DeleteAgentReq) (resp *types.BaseMsgResp, err error) {
	return nil, xerr.Forbidden("common.forbidden")

	//if req == nil {
	//	req = &types.DeleteAgentReq{}
	//}
	//_, err = l.svcCtx.AgentRpc.DeleteAgent(l.ctx, &agentpb.DeleteAgentReq{
	//	AgentId: req.AgentId,
	//})
	//if err != nil {
	//	return nil, err
	//}
	//return &types.BaseMsgResp{Result: "ok"}, nil
}
