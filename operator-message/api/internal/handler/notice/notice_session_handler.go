// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/notice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// Authorization认证后写入通知专用HttpOnly Cookie；同源或配置允许的Origin
func NoticeSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext(r, false) // 会话入口从Authorization读Token，不能用旧通知Cookie代替。
		if !allowedOrigin(r, svcCtx) {
			writeNoticeError(w, status.Error(codes.PermissionDenied, "通知会话来源无效"))
			return
		}
		l := notice.NewNoticeSessionLogic(ctx, svcCtx) // 只创建Logic，下一行才调用Core核对身份和权限。
		resp, err := l.NoticeSession()
		if err != nil {
			writeNoticeError(w, err)
		} else {
			w.Header().Set("Cache-Control", "no-store")
			// 将原访问令牌写入响应头供浏览器保存；Expires只沿用原到期时间，不延长登录。
			http.SetCookie(w, &http.Cookie{
				Name:     noticeCookie,                               // 仅通知WS使用，不改变原Core登录。
				Value:    ctxdata.RawTokenFromCtx(ctx),               // 已由Core核实，不返回JSON或日志。
				Path:     "/admin/notice",                            // 限定消息接口路径。
				HttpOnly: true,                                       // 浏览器脚本不能读取。
				Secure:   !svcCtx.Config.NoticeSocket.InsecureCookie, // 默认正式环境HTTPS/WSS。
				SameSite: http.SameSiteStrictMode,                    // 默认只支持同站部署。
				Expires:  time.Unix(resp.ExpiresAt, 0),               // 不延长原令牌。
			})
			response.OkCtx(ctx, w, resp)
		}
	}
}
