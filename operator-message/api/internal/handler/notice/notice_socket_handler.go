// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"bufio"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// 通知WebSocket，Cookie认证；ready后补查列表，notice_created提醒查询；不代表已读
func NoticeSocketHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, true) // 仅从通知专用Cookie取登录令牌，URL和Authorization不能替代。
		hasQuery := r.URL.RawQuery != ""
		r.URL.RawQuery = "" // 禁止URL令牌，不把被拒绝的查询参数写入请求日志。
		r.RequestURI = r.URL.Path
		if hasQuery || !allowedOrigin(r, svcCtx) {
			writeNoticeError(w, status.Error(codes.PermissionDenied, "通知WS来源或参数无效"))
			return
		}
		l := notice.NewNoticeSocketLogic(ctx, svcCtx)
		identity, err := l.NoticeSocket() // 此处实际校验身份和权限，失败在升级之前返回HTTP错误。
		if err != nil {
			writeNoticeError(w, err)
			return
		}
		// 已由上方完整Origin检查授权，库默认仍核对同源及显式允许主机。
		writer := socketResponseWriter{
			ResponseWriter: w, // 保留日志及状态码包装，仅在升级后解除连接截止时间。
		}
		// 身份与来源检查都通过后才实际升级为WS，后续响应通过该连接发送。
		conn, err := websocket.Accept(writer, r, &websocket.AcceptOptions{
			OriginPatterns: socketOrigins(svcCtx), // 来自服务配置，不取请求任意参数。
		})
		if err != nil {
			return
		}
		l.Serve(conn, identity) // 升级后不能再输出普通HTTP响应。
	}
}

// socketOrigins 将已经完整匹配的Origin配置交给WS库，额外来源不能使用通配符。
func socketOrigins(service *svc.ServiceContext) []string {
	var result []string
	for _, origin := range service.Config.NoticeSocket.AllowedOrigins {
		value, err := url.Parse(origin)
		if err == nil && value.Host != "" {
			result = append(result, value.Host)
		}
	}
	return result
}

// socketResponseWriter 只处理通知WS升级，不要求日志包装提供SetReadDeadline或Unwrap。
type socketResponseWriter struct {
	http.ResponseWriter
}

// Hijack 在升级取得真实连接后解除读写截止时间；失败关闭连接，普通HTTP超时保持原值。
func (w socketResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buffer, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	if err = conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, buffer, nil
}
