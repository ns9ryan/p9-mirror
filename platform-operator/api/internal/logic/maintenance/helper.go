package maintenance

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
)

// maintenanceResults 只转换已保存结果，不把投递ID当成踢线成功。
func maintenanceResults(rows []*message.MaintenanceResult) []types.MaintenanceResult {
	result := make([]types.MaintenanceResult, 0, len(rows))
	for _, row := range rows {
		result = append(result, types.MaintenanceResult{
			OperatorID: row.GetOperatorId(), // 目标分站ID。
			Revision:   row.GetRevision(),   // 本次保存的维护版本。
			NoticeID:   row.GetNoticeId(),   // 对应下发指令ID，不是执行完成标记。
		})
	}
	return result
}

// maintenanceContext 复用总站Core认证与接口授权；创建和列表分别核对自己的固定路由。
func maintenanceContext(ctx context.Context, svcCtx *svc.ServiceContext, path string) (context.Context, error) {
	action := "查询分站维护"
	if path == "/operator-maintenance/save" {
		action = "设置分站维护"
	}
	token := ctxdata.RawTokenFromCtx(ctx)
	if token == "" {
		return ctx, status.Error(codes.Unauthenticated, "请先登录总站")
	}
	// 校验令牌的失败及慢调用日志只记录方法和耗时，避免底层输出完整Token。
	zrpc.DontLogClientContentForMethod("/core.Core/checkToken")
	// 调用总站Core检查Token有效性与总站访问身份，不在这里登记权限目录。
	identity, err := svcCtx.Core.CheckToken(ctx, &coreclient.CheckTokenReq{
		AccessToken: token, // Authorization原文，不记录日志。
	})
	if err != nil {
		return ctx, err
	}
	if !identity.GetIsPlatform() || identity.GetUserId() <= 0 || identity.GetTokenType() != "access" {
		return ctx, status.Errorf(codes.PermissionDenied, "仅总站管理员可%s", action)
	}
	claims := &ctxdata.Claims{
		UserID:       identity.UserId,       // Core核实的管理员ID。
		UserCode:     identity.UserCode,     // 管理员编码。
		Username:     identity.Username,     // 管理员账号。
		OperatorCode: identity.OperatorCode, // 总站权限作用域。
		RoleCodes:    identity.RoleCodes,    // 已核实角色。
		IsPlatform:   true,                  // 已核对总站身份。
		TokenType:    "access",              // 只允许访问令牌。
	}
	ctx = ctxdata.WithClaims(ctx, claims)
	// 使用现有common的基础身份字段；总站类型经标准RPC元数据传递，不要求升级依赖。
	outgoing, _ := metadata.FromOutgoingContext(ctx)
	outgoing = outgoing.Copy()
	outgoing.Set("x-user-type", "platform")
	ctx = metadata.NewOutgoingContext(ctx, outgoing) // 供本站RPC读取，不能被请求JSON覆盖。
	// 调用总站Core的Enforce检查本次接口权限，不把创建权限当成列表权限。
	permission, err := svcCtx.Core.Enforce(ctx, &coreclient.EnforceReq{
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

// maintenanceMessages 转换查询和日志共用文案，保持空数组，正文按纯文本展示。
func maintenanceMessages(messages []*message.MaintenanceText) []types.MaintenanceText {
	result := make([]types.MaintenanceText, 0, len(messages))
	for _, item := range messages {
		result = append(result, types.MaintenanceText{
			LanguageCode: item.GetLanguageCode(), // 已保存的语言编码。
			Text:         item.GetText(),         // 当前计划或历史快照正文。
		})
	}
	return result
}
