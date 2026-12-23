package maintenance

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/core/rpc/internal/svc"
	pb "oa.98ent.com/p9/core/rpc/types/core"
)

type RevokeUserSessionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRevokeUserSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RevokeUserSessionLogic {
	return &RevokeUserSessionLogic{
		ctx:    ctx,                   // 当前RPC调用。
		svcCtx: svcCtx,                // 原Core依赖。
		Logger: logx.WithContext(ctx), // 日志不记录会话快照。
	}
}

// RevokeUserSession 只处理已认证的单个维护任务，不执行维护计划。
func (l *RevokeUserSessionLogic) RevokeUserSession(in *pb.RevokeUserSessionReq) (*pb.RevokeUserSessionResp, error) {
	result, err := l.svcCtx.Deps.RevokeUserSession(l.ctx, in)
	return result, maintenanceError(l.Logger, err)
}
