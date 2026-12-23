// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package maintenance

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-admin-api/internal/logic/maintenance"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
)

// 公开查询维护事件文案，只返回时间与文字，不写库、不要求登录
func MaintenanceDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().
			Set("Cache-Control", "no-store") // 登录前也能读取，维护状态不允许复用旧缓存。
		var req types.MaintenanceDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeMaintenanceStatusError(w, status.Error(codes.InvalidArgument, "分站编码或维护事件ID格式错误"))
			return
		}

		l := maintenance.NewMaintenanceDetailLogic(r.Context(), svcCtx)
		resp, err := l.MaintenanceDetail(&req)
		if err != nil {
			writeMaintenanceStatusError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
