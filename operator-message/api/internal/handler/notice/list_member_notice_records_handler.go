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

// 分站管理员查询本站会员通知发送记录，须登录及独立列表权限，只读统计投递和阅读结果
func ListMemberNoticeRecordsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 提取访问令牌和来源IP，实际认证在Logic中执行。
		var req types.ListMemberNoticeRecordsRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "请求格式错误，请检查分页和筛选参数"))
			return
		}

		w.Header().Set("Cache-Control", "no-store") // 管理员发送记录不允许HTTP缓存复用。
		l := notice.NewListMemberNoticeRecordsLogic(ctx, svcCtx)
		// Logic校验本站管理员及独立列表权限，再调用消息RPC查询，不写库或发送MQTT。
		resp, err := l.ListMemberNoticeRecords(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
