// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package auditlog

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/agent-admin-api/internal/logic/agent/auditlog"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
)

// 操作日志动作键选项列表（用于前端 select）
func ListAuditOpActionKeysHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := auditlog.NewListAuditOpActionKeysLogic(r.Context(), svcCtx)
		resp, err := l.ListAuditOpActionKeys()
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
