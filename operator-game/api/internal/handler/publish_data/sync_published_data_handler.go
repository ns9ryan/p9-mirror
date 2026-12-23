// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package publish_data

import (
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/operator-game/api/internal/logic/publish_data"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
)

func SyncPublishedDataHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.SyncPublishedDataReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		logx.Infof("[API-Handler] 接收 POST /operator-game/publish-data/sync 请求 | op_code=%s, remote_addr=%s", req.OpCode, r.RemoteAddr)

		l := publish_data.NewSyncPublishedDataLogic(r.Context(), svcCtx)
		resp, err := l.SyncPublishedData(&req)
		if err != nil {
			logx.Errorf("[API-Handler] 处理请求失败 | op_code=%s, error=%v", req.OpCode, err)
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			logx.Infof("[API-Handler] 请求处理完成 | op_code=%s, success=%v", req.OpCode, resp.Success)
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
