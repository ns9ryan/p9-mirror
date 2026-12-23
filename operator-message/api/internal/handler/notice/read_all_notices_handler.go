// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// 全部已读：标记当前管理员的全部有效未读通知，保留首次阅读时间，不恢复已清空通知；无需参数
func ReadAllNoticesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false)             // 复用Authorization令牌和来源IP，身份及权限在Logic中核验。
		w.Header().Set("Cache-Control", "no-store") // 不缓存个人操作结果。
		l := notice.NewReadAllNoticesLogic(ctx, svcCtx)
		// 无需用户、分站或通知ID，RPC批量处理当前管理员的有效未读通知。
		resp, err := l.ReadAllNotices()
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
