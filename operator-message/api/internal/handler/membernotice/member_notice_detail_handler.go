// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/membernotice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

// 临时Token会员详情，查询不自动标记已读
func MemberNoticeDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := memberRequestContext(w, r) // 提取Bearer临时Token，身份解析由Logic统一执行。
		if !ok {
			return
		}
		var req types.MemberNoticeDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeMemberError(w, err)
			return
		}

		l := membernotice.NewMemberNoticeDetailLogic(ctx, svcCtx)
		resp, err := l.MemberNoticeDetail(&req) // Logic直接调用会员消息RPC，Handler不访问数据库。
		if err != nil {
			writeMemberError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
