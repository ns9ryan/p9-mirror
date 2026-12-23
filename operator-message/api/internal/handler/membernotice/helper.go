package membernotice

import (
	"context"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/response"
)

// memberRequestContext 提取临时访问令牌供Logic解析，移除原凭据避免参数错误日志泄露，不写库。
func memberRequestContext(w http.ResponseWriter, r *http.Request) (context.Context, bool) {
	w.Header().Set("Cache-Control", "no-store") // 收件及个人状态不允许缓存复用。
	values := r.Header.Values("Authorization")
	r.Header.Del("Authorization") // 后续解析及错误响应不记录原始Token。
	r.Header.Del("Cookie")        // 会员接口不接受管理员通知Cookie身份。
	if len(values) != 1 || len(values[0]) > 512 {
		writeMemberError(w, status.Error(codes.Unauthenticated, "请提供会员临时访问令牌"))
		return nil, false
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		writeMemberError(w, status.Error(codes.Unauthenticated, "请提供会员临时访问令牌"))
		return nil, false
	}
	return ctxdata.WithRawToken(r.Context(), parts[1]), true // 仅传给当前请求Logic，不发送给管理员Core。
}

// writeMemberError 沿用通知成功及错误结构，保留400/404语义且不暴露下游连接或数据库信息。
func writeMemberError(w http.ResponseWriter, err error) {
	value := response.FromError(err)
	if status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded {
		value.Status = http.StatusServiceUnavailable
	}
	if value.Status >= 500 {
		value.Message = "会员通知服务暂不可用，请稍后重试"
	}
	httpx.WriteJson(w, value.Status, map[string]any{
		"code": value.Status,  // 失败码与HTTP状态一致。
		"msg":  value.Message, // 通用错误不含SQL、密码或内部地址。
	})
}
