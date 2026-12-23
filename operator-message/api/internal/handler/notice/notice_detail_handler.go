// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

// 查询本站通知详情，不隐式标记已读
func NoticeDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 从Authorization提取Token和请求IP，真实认证由Logic执行。
		var req types.NoticeDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, err)
			return
		}

		w.Header().Set("Cache-Control", "no-store") // 当前管理员的通知与已读结果不允许被HTTP缓存复用。
		l := notice.NewNoticeDetailLogic(ctx, svcCtx)
		// 调用对应Logic完成Core校验和消息RPC操作，Handler只解析请求并转换HTTP响应。
		resp, err := l.NoticeDetail(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
