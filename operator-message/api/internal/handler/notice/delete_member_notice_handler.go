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

// 分站管理员软删除本站会员通知并停止待发送提醒，重复删除返回首次结果
func DeleteMemberNoticeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false)             // 提取原令牌，本站身份及删除权限由Logic核实。
		w.Header().Set("Cache-Control", "no-store") // 删除操作及结果不允许缓存。
		var req types.DeleteMemberNoticeRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeNoticeError(w, status.Error(codes.InvalidArgument, "通知ID格式错误"))
			return
		}

		l := notice.NewDeleteMemberNoticeLogic(ctx, svcCtx)
		// Logic调用消息RPC执行软删除和停止提醒，Handler不直接操作数据库。
		resp, err := l.DeleteMemberNotice(&req)
		if err != nil {
			writeNoticeError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
