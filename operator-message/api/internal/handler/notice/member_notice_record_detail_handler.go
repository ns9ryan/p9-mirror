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

// 分站管理员查询本站会员通知完整正文和投递汇总，不改变阅读状态
func MemberNoticeRecordDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 先提取令牌，实际认证在Logic执行。
		var req types.MemberNoticeRecordDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "通知ID格式错误"))
			return
		}

		w.Header().Set("Cache-Control", "no-store") // 本站通知正文不允许HTTP缓存复用。
		l := notice.NewMemberNoticeRecordDetailLogic(ctx, svcCtx)
		// Logic核对本站管理员和详情权限，再调用消息RPC；不修改已读或发送状态。
		resp, err := l.MemberNoticeRecordDetail(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
