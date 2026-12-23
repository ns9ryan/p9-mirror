package maintenance

import (
	"context"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/common/utils"
)

// requestContext 仅提取原令牌和来源IP；有效性及路由权限由对应Logic调用Core校验。
func requestContext(r *http.Request) context.Context {
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(token) >= 7 && strings.EqualFold(token[:7], "Bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	// 令牌转入上下文后清除原认证头，防止HTTP错误日志输出凭据。
	r.Header.Del("Authorization")
	r.Header.Del("Cookie")
	ctx := ctxdata.WithRawToken(r.Context(), token)
	return ctxdata.WithClientIP(ctx, utils.ClientIP(r)) // 与登录令牌绑定IP核对，不记录Token。
}

// writeMaintenanceError 沿用创建接口的HTTP错误格式，屏蔽未知内部故障，不影响原Ping。
func writeMaintenanceError(w http.ResponseWriter, err error) {
	e := response.FromError(err)
	switch status.Code(err) {
	case codes.AlreadyExists, codes.Aborted:
		e.Status = http.StatusConflict
	case codes.Unavailable, codes.DeadlineExceeded:
		e.Status = http.StatusServiceUnavailable
	}
	if e.Status >= 500 {
		e.Message = "维护服务暂不可用，请稍后重试"
	}
	httpx.WriteJson(w, e.Status, map[string]any{
		"code": e.Status,  // HTTP状态与业务状态一致。
		"msg":  e.Message, // 不泄露SQL、连接或堆栈信息。
	})
}
