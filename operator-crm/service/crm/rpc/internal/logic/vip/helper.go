package viplogic

import (
	"context"
	"regexp"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
)

// iconOperatorPattern 限制业务站点编码为1至64个安全字符，不包含路径分隔符。
var iconOperatorPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// iconOperator 复用认证上下文，只允许分站运营身份处理本站图标，不接受请求指定站点。
func iconOperator(ctx context.Context) (string, error) {
	claims, ok := ctxdata.OperatorClaimsFromCtx(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, i18n.Unauthorized)
	}
	if claims.IsPlatform || claims.TokenType == ctxdata.TokenTypePreview ||
		!iconOperatorPattern.MatchString(claims.OperatorCode) {
		return "", status.Error(codes.PermissionDenied, "common.forbidden")
	}
	return claims.OperatorCode, nil
}

// iconDBError 供修改和恢复共用，沿用原数据库错误分类及公共错误转换，不执行数据库操作。
func iconDBError(err error) error {
	switch {
	case ent.IsNotFound(err):
		// 本站记录不存在时保留不存在语义，不转换为内部错误。
		return xerr.RpcErr(xerr.EntNotFound(i18n.InvalidParam, err))
	case ent.IsConstraintError(err):
		// 保留唯一索引等数据库约束冲突语义。
		return xerr.RpcErr(xerr.EntConstraintError(i18n.InvalidParam, err))
	case ent.IsValidationError(err):
		// Ent字段校验失败仍作为参数错误处理。
		return xerr.RpcErr(xerr.EntValidationError(i18n.InvalidParam, err))
	default:
		// 未知错误继续交给现有公共组件记录并转换，不直接用数据库错误文本作为业务提示。
		return xerr.RpcErr(err)
	}
}
