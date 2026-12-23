// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/api/internal/connection"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

type NoticeSocketLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewNoticeSocketLogic 创建通知WS逻辑，复用当前请求的上下文和日志。
func NewNoticeSocketLogic(ctx context.Context, svcCtx *svc.ServiceContext) *NoticeSocketLogic {
	return &NoticeSocketLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// NoticeSocket 校验通知Cookie对应的管理员身份与权限，返回连接及后续复核所需身份。
func (l *NoticeSocketLogic) NoticeSocket() (*connection.Identity, error) {
	if l.svcCtx.Events == nil {
		return nil, status.Error(codes.Unavailable, "通知Redis未配置，实时连接未启用")
	}
	// 调用本站Core核对通知Cookie中原访问令牌和WS接口权限，尚未升级连接。
	_, claims, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/notice/ws", http.MethodGet)
	if err != nil {
		return nil, err
	}
	return &connection.Identity{
		OperatorCode: claims.OperatorCode, // 来自本站Core。
		UserID:       claims.UserID,       // 当前管理员。
		Check: func(ctx context.Context) error {
			// 已连接后仍复核原令牌及权限，撤权、过期或Core故障由Serve结束当前WS。
			_, current, checkErr := authenticate(ctx, l.svcCtx, l.Logger, "/admin/notice/ws", http.MethodGet)
			if checkErr != nil {
				return checkErr
			}
			if current.OperatorCode != claims.OperatorCode || current.UserID != claims.UserID {
				return status.Error(codes.PermissionDenied, "通知连接身份已变化")
			}
			return nil
		}, // 发送前及心跳时重新检查失效、撤权和服务可用性。
	}, nil
}

// Serve 保持单个WS直到断开或权限失效，网络处理不回写PG或改变已读。
func (l *NoticeSocketLogic) Serve(conn *websocket.Conn, identity *connection.Identity) {
	defer conn.CloseNow()
	// 交给浏览器连接管理器发送ready、入库提醒和心跳，期间不回写阅读状态。
	if err := l.svcCtx.Connections.Serve(l.ctx, conn, *identity); err != nil {
		l.Infow("管理员通知WS结束",
			logx.Field("operator_code", identity.OperatorCode),
			logx.Field("user_id", identity.UserID),
			logx.Field("error", err))
		_ = conn.Close(websocket.StatusPolicyViolation, "连接结束，请重新认证并补查通知")
	}
}
