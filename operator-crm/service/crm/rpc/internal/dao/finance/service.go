package finance

import (
	"context"
	"strconv"
	"strings"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/agentuser"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
)

const (
	defaultPageSize int32 = 20
	maxPageSize     int32 = 100
)

// Service 财务数据访问（存款订单 + 流水）。
type Service struct {
	DB *ent.Client
}

// New 创建财务服务。
func New(db *ent.Client) *Service {
	return &Service{DB: db}
}

func requireOperator(ctx context.Context) (context.Context, string, error) {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c == nil || strings.TrimSpace(c.OperatorCode) == "" {
		return ctx, "", xerr.Unauthorized(i18n.Unauthorized)
	}
	code := strings.TrimSpace(c.OperatorCode)
	return ctxdata.WithOperatorCode(ctx, code), code, nil
}

// agentScopeFromCtx 调用方是代理身份时返回其 ID（作为数据范围限制），管理员返回 0（不限）。
func agentScopeFromCtx(ctx context.Context) int64 {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c != nil && c.UserType.IsAgent() {
		return c.UserID
	}
	return 0
}

// claimsOperatorIDs 返回 (userID, userType)。
// userType: 1=分站管理员 2=分站代理
func claimsOperatorIDs(ctx context.Context) (int64, int8) {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c == nil {
		return 0, constants.CreateTypeOperator
	}
	utype := constants.CreateTypeOperator
	if c.UserType.IsAgent() {
		utype = constants.CreateTypeAgent
	}
	return c.UserID, utype
}

// requireClaims 获取已登录用户的 Claims，要求 UserID > 0。
func requireClaims(ctx context.Context) (context.Context, *ctxdata.Claims, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return ctx, nil, err
	}
	c := ctxdata.ClaimsFromCtx(ctx)
	if c == nil || c.UserID <= 0 {
		return ctx, nil, xerr.Unauthorized(i18n.Unauthorized)
	}
	return ctx, c, nil
}

// requireUID 验证登录并返回 uid/utype。
func requireUID(ctx context.Context) (context.Context, int64, int8, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return ctx, 0, 0, err
	}
	uid, utype := claimsOperatorIDs(ctx)
	if uid <= 0 {
		return ctx, 0, 0, xerr.Unauthorized(i18n.Unauthorized)
	}
	return ctx, uid, utype, nil
}

func mapEntErr(err error) error {
	if err == nil {
		return nil
	}
	if ent.IsConstraintError(err) {
		return xerr.EntConstraintError(i18n.AgentConflict, err)
	}
	if ent.IsValidationError(err) {
		return xerr.EntValidationError(i18n.InvalidParam, err)
	}
	return err
}

// secondAuditThreshold 返回触发二审的存款金额阈值（分）。
func secondAuditThreshold(configDisplayAmount, currencyFactor int64) int64 {
	return configDisplayAmount * currencyFactor
}

// hasRoleCode 判断 claims.RoleCodes 中是否包含指定角色代码。
func hasRoleCode(c *ctxdata.Claims, code string) bool {
	if c == nil {
		return false
	}
	for _, rc := range c.RoleCodes {
		if rc == code {
			return true
		}
	}
	return false
}

// isSuperAdmin 判断当前用户是否为超级管理员。
func isSuperAdmin(c *ctxdata.Claims) bool {
	return hasRoleCode(c, constants.RoleSuperAdmin)
}

// reviewAuditor 从 ctx 中读取审核人标识（用于写入 audit_username）。
func reviewAuditor(ctx context.Context) string {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c == nil {
		return ""
	}
	if v := strings.TrimSpace(c.Username); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.UserCode); v != "" {
		return v
	}
	if c.UserID > 0 {
		return strconv.FormatInt(c.UserID, 10)
	}
	return ""
}

// fetchAgentByID 查询代理基础字段，仅供 finance 包内使用。
func (s *Service) fetchAgentByID(ctx context.Context, id int64, fields ...string) (*ent.AgentUser, error) {
	return s.DB.AgentUser.Query().
		Select(fields...).
		Where(agentuser.IDEQ(id)).
		Only(ctx)
}
