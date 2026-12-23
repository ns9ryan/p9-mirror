package membernotice

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/membernotice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// MemberLogoutHandler 读取当前会员Bearer后退出通知会话，无请求体，不接受目标会员或MQTT用户名。
func MemberLogoutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := memberRequestContext(w, r) // 复用令牌提取及no-store，移除凭据避免日志泄露。
		if !ok {
			return
		}
		logic := membernotice.NewMemberLogoutLogic(ctx, svcCtx)
		result, err := logic.MemberLogout() // 实际撤销由Logic执行，Handler不直接操作Broker或Redis。
		if err != nil {
			writeMemberError(w, err)
			return
		}
		response.OkCtx(ctx, w, result)
	}
}
