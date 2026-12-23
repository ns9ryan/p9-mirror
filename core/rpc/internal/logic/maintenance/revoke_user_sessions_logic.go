package maintenance

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/core/rpc/internal/svc"
	pb "oa.98ent.com/p9/core/rpc/types/core"
)

// RevokeUserSessionsLogic 接收agent的单页改盐请求，凭据和事务处理复用Core业务层。
type RevokeUserSessionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRevokeUserSessionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RevokeUserSessionsLogic {
	return &RevokeUserSessionsLogic{
		ctx:    ctx,                   // 当前RPC的取消和超时信号。
		svcCtx: svcCtx,                // 复用原Core连接及业务依赖，不新增启动条件。
		Logger: logx.WithContext(ctx), // 不记录管理员盐和会话快照。
	}
}

// RevokeUserSessions 最多200人整批成功或整批回滚；未知数据库错误沿用原维护错误转换。
func (l *RevokeUserSessionsLogic) RevokeUserSessions(in *pb.RevokeUserSessionsReq) (*pb.RevokeUserSessionsResp, error) {
	result, err := l.svcCtx.Deps.RevokeUserSessions(l.ctx, in)
	return result, maintenanceError(l.Logger, err)
}
