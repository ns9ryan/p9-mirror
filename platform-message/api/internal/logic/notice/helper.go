package notice

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/platform-message/api/internal/svc"
)

// noticeContext 复用总站Core认证与接口授权；创建和列表分别核对自己的固定路由。
func noticeContext(ctx context.Context, svcCtx *svc.ServiceContext, path string) (context.Context, error) {
	action := "查询通知发送记录"
	if path == "/admin/notice/create" {
		action = "创建通知"
	}
	token := ctxdata.RawTokenFromCtx(ctx)
	if token == "" {
		return ctx, status.Error(codes.Unauthenticated, "请先登录总站")
	}
	// 校验令牌的失败及慢调用日志只记录方法和耗时，避免底层输出完整Token。
	zrpc.DontLogClientContentForMethod("/core.Core/checkToken")
	// 调用总站Core检查Token有效性与总站访问身份，不在这里登记权限目录。
	identity, err := svcCtx.CoreRpc.CheckToken(ctx, &coreclient.CheckTokenReq{
		AccessToken: token, // Authorization原文，不记录日志。
	})
	if err != nil {
		return ctx, err
	}
	if !identity.GetIsPlatform() || identity.GetUserId() <= 0 || identity.GetTokenType() != "access" {
		return ctx, status.Errorf(codes.PermissionDenied, "仅总站管理员可%s", action)
	}
	claims := &ctxdata.Claims{
		UserID:       identity.UserId,          // Core核实的管理员ID。
		UserCode:     identity.UserCode,        // 管理员编码。
		Username:     identity.Username,        // 管理员账号。
		UserType:     ctxdata.UserTypePlatform, // 总站身份。
		OperatorCode: identity.OperatorCode,    // 总站权限作用域。
		RoleCodes:    identity.RoleCodes,       // 已核实角色。
		IsPlatform:   true,                     // 已核对总站身份。
		TokenType:    ctxdata.TokenTypeAccess,  // 只允许访问令牌。
	}
	ctx = ctxdata.WithClaims(ctx, claims) // 供消息RPC和资料RPC读取，不能被请求JSON覆盖。
	// 调用总站Core的Enforce检查本次接口权限，不把创建权限当成列表权限。
	permission, err := svcCtx.CoreRpc.Enforce(ctx, &coreclient.EnforceReq{
		RoleCodes:    claims.RoleCodes,    // 当前访问者角色。
		OperatorCode: claims.OperatorCode, // 当前访问者作用域。
		Path:         path,                // 由对应Logic固定传入。
		Method:       http.MethodPost,     // 创建和列表均为POST。
	})
	if err != nil {
		return ctx, err
	}
	if !permission.GetAllowed() {
		return ctx, status.Errorf(codes.PermissionDenied, "没有%s的权限", action)
	}
	return ctx, nil
}
