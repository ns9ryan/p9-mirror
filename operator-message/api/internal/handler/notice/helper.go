package notice

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

const noticeCookie = "operator_notice_session"

// requestContext HTTP接口保持Authorization认证；仅WS从专用HttpOnly Cookie读取令牌。
func requestContext(r *http.Request, cookie bool) context.Context {
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	if cookie {
		token = ""
		if value, err := r.Cookie(noticeCookie); err == nil {
			token = value.Value
		}
	}
	if len(token) >= 7 && strings.EqualFold(token[:7], "Bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	// go-zero错误和详细日志可能输出请求头；令牌转入上下文后立即移除原头。
	r.Header.Del("Authorization")
	r.Header.Del("Cookie")
	ctx := ctxdata.WithRawToken(r.Context(), token)
	return ctxdata.WithClientIP(ctx, utils.ClientIP(r))
}

// allowedOrigin 默认同源；额外完整Origin必须显式配置，不允许通配符或携带路径凭据。
func allowedOrigin(r *http.Request, service *svc.ServiceContext) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // 非浏览器仍须同样认证和权限，WS不允许URL传Token。
	}
	value, err := url.Parse(origin)
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" {
		return false
	}
	if (value.Scheme != "http" && value.Scheme != "https") || value.Path != "" {
		return false
	}
	if strings.EqualFold(value.Host, r.Host) {
		return true
	}
	for _, candidate := range service.Config.NoticeSocket.AllowedOrigins {
		if candidate == origin {
			return true
		}
	}
	return false
}

// writeNoticeError 保留认证、权限和参数语义，未知数据库与连接错误不暴露给前端。
func writeNoticeError(w http.ResponseWriter, err error) {
	value := response.FromError(err)
	if status.Code(err) == codes.AlreadyExists {
		value.Status = http.StatusConflict // 创建请求编号已被不同内容使用，保留409语义。
	}
	if status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded {
		value.Status = http.StatusServiceUnavailable
	}
	if value.Status >= 500 {
		value.Message = "通知服务暂不可用，请稍后重试"
	}
	httpx.WriteJson(w, value.Status, map[string]any{
		"code": value.Status,  // 与HTTP状态一致。
		"msg":  value.Message, // 不含内部SQL、凭据和连接信息。
	})
}
