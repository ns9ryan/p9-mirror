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

// 分站管理员分页查询本站会员通知原接收对象及各自投递和阅读结果
func ListMemberNoticeReceiversHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 提取令牌及来源，交Logic核对身份和权限。
		var req types.ListMemberNoticeReceiversRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "通知ID或分页格式错误"))
			return
		}

		w.Header().Set("Cache-Control", "no-store") // 接收会员明细不允许HTTP缓存复用。
		l := notice.NewListMemberNoticeReceiversLogic(ctx, svcCtx)
		// Logic校验本站管理员及明细权限，再查询消息RPC，不触发重发或修改个人状态。
		resp, err := l.ListMemberNoticeReceivers(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
