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

// 手动创建总站到分站的官方通知，须总站访问令牌和接口权限
func CreateNoticeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r) // 解析前提取并清除认证头，参数错误也不记录凭据。
		// 解析完整JSON请求，格式错误直接返回，不调用创建Logic或消息RPC。
		var req types.CreateNoticeRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "请求格式错误，请检查必填字段"))
			return
		}

		l := notice.NewCreateNoticeLogic(ctx, svcCtx) // 仅创建当前请求的Logic，此行尚未校验身份或保存通知。
		// 执行业务入口：认证、权限、接收范围核实和消息RPC保存；返回统一HTTP响应。
		resp, err := l.CreateNotice(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
