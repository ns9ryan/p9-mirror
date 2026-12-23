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

// ListMemberNoticesHandler 提取临时Token并解析分页参数，身份由Logic获取。
func ListMemberNoticesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := memberRequestContext(w, r) // 提取Bearer临时Token，身份解析由Logic统一执行。
		if !ok {
			return
		}
		var req types.ListMemberNoticesRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeMemberError(w, err)
			return
		}

		l := membernotice.NewListMemberNoticesLogic(ctx, svcCtx)
		resp, err := l.ListMemberNotices(&req) // Logic直接调用会员消息RPC，Handler不访问数据库。
		if err != nil {
			writeMemberError(w, err)
		} else {
			response.OkCtx(r.Context(), w, resp)
		}
	}
}
