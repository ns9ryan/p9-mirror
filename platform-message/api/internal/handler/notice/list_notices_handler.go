// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/platform-message/api/internal/logic/notice"
	"oa.98ent.com/p9/platform-message/api/internal/svc"
	"oa.98ent.com/p9/platform-message/api/internal/types"
)

// 总站官方通知发送记录列表，须总站访问令牌和列表接口权限
func ListNoticesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r) // 解析前提取并清除认证头，参数错误也不记录凭据。
		var req types.ListNoticesRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "请求格式错误，请检查分页和筛选参数"))
			return
		}

		w.Header().Set("Cache-Control", "no-store")  // 管理记录与账号资料不允许被HTTP缓存复用。
		l := notice.NewListNoticesLogic(ctx, svcCtx) // 只构造Logic，此时尚未查询。
		// 对应Logic完成Core身份、列表权限和消息RPC查询；Handler仅转换HTTP响应。
		resp, err := l.ListNotices(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
