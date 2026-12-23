// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package maintenance

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/platform-operator/api/internal/logic/maintenance"
	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
)

// 总站设置分站后台维护、恢复开放或单独踢管理员，单条及批量共用，不处理会员或H5
func SaveMaintenanceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r) // 先提取并移除令牌，认证和权限检查由Logic执行。
		w.Header().
			Set("Cache-Control", "no-store") // 维护计划和操作响应不缓存。
		var req types.SaveMaintenanceRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeMaintenanceError(w, status.Error(codes.InvalidArgument, "维护请求格式错误"))
			return
		}

		l := maintenance.NewSaveMaintenanceLogic(ctx, svcCtx)
		resp, err := l.SaveMaintenance(&req)
		if err != nil {
			writeMaintenanceError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
