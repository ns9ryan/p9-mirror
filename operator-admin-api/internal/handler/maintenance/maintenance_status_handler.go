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

// 登录页公开查询分站后台维护状态，不写库，不执行计划，不要求登录
func MaintenanceStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().
			Set("Cache-Control", "no-store") // 登录前也能读取，维护状态不允许复用旧缓存。
		var req types.MaintenanceStatusRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeMaintenanceStatusError(w, status.Error(codes.InvalidArgument, "分站编码格式错误"))
			return
		}

		l := maintenance.NewMaintenanceStatusLogic(r.Context(), svcCtx)
		resp, err := l.MaintenanceStatus(&req)
		if err != nil {
			writeMaintenanceStatusError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}

// writeMaintenanceStatusError 保留原维护查询的400/503响应，内部错误不下发连接或SQL细节。
func writeMaintenanceStatusError(w http.ResponseWriter, err error) {
	responseError := response.FromError(err)
	if status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded {
		responseError.Status = http.StatusServiceUnavailable
	}
	if responseError.Status >= 500 {
		responseError.Message = "维护服务暂不可用，请稍后重试"
	}
	httpx.WriteJson(w, responseError.Status, map[string]any{
		"code": responseError.Status,  // 与HTTP状态一致。
		"msg":  responseError.Message, // 不返回内部调试信息。
	})
}
