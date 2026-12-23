// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	agentconv "oa.98ent.com/p9/agent-admin-api/internal/logic/agent"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListAgentOpLogsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 操作日志列表
func NewListAgentOpLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListAgentOpLogsLogic {
	return &ListAgentOpLogsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListAgentOpLogsLogic) ListAgentOpLogs(req *types.ListAgentOpLogsReq) (resp *types.ListAgentOpLogsResp, err error) {
	if req == nil {
		req = &types.ListAgentOpLogsReq{}
	}
	rpcResp, err := l.svcCtx.AgentRpc.ListAgentOpLogs(l.ctx, &agentpb.ListAgentOpLogsReq{
		OpTargetId:   req.OpTargetId,
		OpTargetType: req.OpTargetType,
		Page:         req.Page,
		PageSize:     req.PageSize,
		TimeStart:    req.TimeStart,
		TimeEnd:      req.TimeEnd,
		Result:       req.Result,
	})
	if err != nil {
		return nil, err
	}
	list := make([]types.AgentOpLogItem, 0, len(rpcResp.GetList()))
	for _, it := range rpcResp.GetList() {
		list = append(list, agentconv.AgentOpLogItemFromPB(it))
	}
	return &types.ListAgentOpLogsResp{List: list, Total: rpcResp.GetTotal()}, nil
}
