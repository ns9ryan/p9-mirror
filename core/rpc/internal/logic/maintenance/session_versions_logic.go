package maintenance

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/core/rpc/internal/svc"
	pb "oa.98ent.com/p9/core/rpc/types/core"
)

type SessionVersionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSessionVersionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SessionVersionsLogic {
	return &SessionVersionsLogic{
		ctx:    ctx,                   // 当前RPC调用。
		svcCtx: svcCtx,                // 原Core依赖。
		Logger: logx.WithContext(ctx), // 日志不记录会话快照。
	}
}

// SessionVersions 只处理已认证的单个维护任务，不执行维护计划。
func (l *SessionVersionsLogic) SessionVersions(in *pb.SessionVersionsReq) (*pb.SessionVersionsResp, error) {
	result, err := l.svcCtx.Deps.SessionVersions(l.ctx, in)
	return result, maintenanceError(l.Logger, err)
}
