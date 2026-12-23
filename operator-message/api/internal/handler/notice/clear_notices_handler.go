// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// 清空当前管理员已有的有效通知，保留正文及阅读时间，新接收通知不受影响；无需参数
func ClearNoticesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false)             // 使用现有登录令牌，不接受请求参数覆盖管理员身份。
		w.Header().Set("Cache-Control", "no-store") // 清空结果仅属于当前账号。
		l := notice.NewClearNoticesLogic(ctx, svcCtx)
		// 只委托对应Logic执行认证及RPC清空，Handler不访问数据库。
		resp, err := l.ClearNotices()
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
