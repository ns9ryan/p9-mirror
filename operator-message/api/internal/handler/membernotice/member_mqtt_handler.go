// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-message/api/internal/logic/membernotice"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
)

// 内部临时会员Token领取MQTT只读凭据；当前不验证Token签名，不影响登录主流程
func MemberMqttHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := memberRequestContext(w, r) // 复用会员Bearer提取与no-store，不读取管理员Cookie。
		if !ok {
			return
		}
		l := membernotice.NewMemberMqttLogic(ctx, svcCtx)
		resp, err := l.MemberMqtt() // 身份和精确主题由Logic核对，不接受客户端提交的会员范围。
		if err != nil {
			writeMemberError(w, err)
		} else {
			response.OkCtx(ctx, w, resp)
		}
	}
}
