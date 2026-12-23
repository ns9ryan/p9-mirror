// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

// 分站管理员创建指定会员通知，保存成功后返回；不等待后台MQTT提醒。
func CreateMemberNoticeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 提取原Token及请求IP，认证和权限检查在Logic中执行。
		var req types.CreateMemberNoticeRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "请求参数格式不正确")) // JSON或必填字段解析失败返回400。
			return
		}

		w.Header().Set("Cache-Control", "no-store") // 创建结果只属于当前分站和发送管理员。
		l := notice.NewCreateMemberNoticeLogic(ctx, svcCtx)
		// 调用Logic核对管理员、CRM会员及重复请求，再交消息RPC事务保存。
		resp, err := l.CreateMemberNotice(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
