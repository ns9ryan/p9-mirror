// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// 查询当前管理员未读数量
func UnreadCountHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store") // 当前管理员的通知与已读结果不允许被HTTP缓存复用。
		l := notice.NewUnreadCountLogic(requestContext(r, false), svcCtx)
		// 调用Logic完成Core校验和消息RPC统计；本接口没有业务请求参数，不写库。
		resp, err := l.UnreadCount()
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
