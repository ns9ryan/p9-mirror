package service

import (
	"context"
	"net"
	"strings"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	coreI18n "oa.98ent.com/p9/core/common/i18n"
	"oa.98ent.com/p9/core/common/jwt"
	"oa.98ent.com/p9/core/rpc/ent"
	"oa.98ent.com/p9/core/rpc/ent/user"
	"oa.98ent.com/p9/core/rpc/model"

	"github.com/zeromicro/go-zero/core/logx"
)

// LoginReq 登录请求
type LoginReq struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	OperatorCode string `json:"operator_code"`
	ClientIP     string `json:"-"`
	UserAgent    string `json:"-"`
}

// TokenInfo 令牌信息
type TokenInfo struct {
	AccessToken   string `json:"access_token"`
	RefreshToken  string `json:"refresh_token"`
	Expire        int64  `json:"expire"`
	RefreshExpire int64  `json:"refresh_expire"`
}

// LoginResult 登录结果
type LoginResult struct {
	Token TokenInfo  `json:"token"`
	User  UserPublic `json:"user"`
}

// RefreshReq 刷新令牌请求
type RefreshReq struct {
	RefreshToken string `json:"refresh_token"`
}

// LogoutReq 退出登录请求
type LogoutReq struct {
	RefreshToken string `json:"refresh_token"`
}

// UserPublic 用户公共信息
type UserPublic struct {
	ID                 int64    `json:"id"`
	UserCode           string   `json:"user_code"`
	Username           string   `json:"username"`
	DisplayName        string   `json:"display_name"`
	OperatorCode       *string  `json:"operator_code,omitempty"`
	IsSuperAdmin       bool     `json:"is_super_admin"`
	Status             int16    `json:"status"`
	RoleCodes          []string `json:"role_codes"`
	RoleNames          []string `json:"role_names"`
	HomePath           string   `json:"home_path,omitempty"`
	CreatedAt          int64    `json:"created_at"`
	LastLoginAt        *int64   `json:"last_login_at,omitempty"`
	Mobile             *string  `json:"mobile,omitempty"`
	Email              *string  `json:"email,omitempty"`
	IPWhitelistEnabled int16    `json:"ip_whitelist_enabled"`
	IPWhitelist        []string `json:"ip_whitelist"`
}

// toPublic 转换为用户公共信息
func toPublic(u *model.User, roles UserRoles) UserPublic {
	if roles.Codes == nil {
		roles.Codes = []string{}
	}
	if roles.Names == nil {
		roles.Names = []string{}
	}
	out := UserPublic{
		ID:                 u.ID,
		UserCode:           u.UserCode,
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		OperatorCode:       u.OperatorCode,
		IsSuperAdmin:       u.IsSuperAdmin,
		Status:             u.Status,
		RoleCodes:          roles.Codes,
		RoleNames:          roles.Names,
		HomePath:           "/dashboard",
		CreatedAt:          u.CreatedAt.Unix(),
		Mobile:             u.Mobile,
		Email:              u.Email,
		IPWhitelistEnabled: u.IPWhitelistEnabled,
		IPWhitelist:        copyStrings(u.IPWhitelist),
	}
	if u.LastLoginAt != nil {
		ts := u.LastLoginAt.Unix()
		out.LastLoginAt = &ts
	}
	return out
}

// Login 登录
func (d *Deps) Login(ctx context.Context, req LoginReq) (*LoginResult, error) {
	req.Username = strings.TrimSpace(req.Username)
	res, u, reason, err := d.doLogin(ctx, req)
	d.writeLoginLog(ctx, req, u, err == nil, reason)
	return res, err
}

// doLogin 执行登录
func (d *Deps) doLogin(ctx context.Context, req LoginReq) (*LoginResult, *model.User, string, error) {
	if req.Username == "" || req.Password == "" {
		return nil, nil, coreI18n.AuthUsernamePasswordRequired, xerr.BadRequest(coreI18n.AuthUsernamePasswordRequired)
	}
	// 登录用户
	u, err := d.loginUser(ctx, req)
	if err != nil {
		return nil, nil, xerr.AsError(err).Message, err
	}
	if u.Status != model.StatusNormal {
		return nil, u, coreI18n.AuthUserDisabled, xerr.Forbidden(coreI18n.AuthUserDisabled)
	}
	if !CheckPassword(u.PasswordHash, req.Password) {
		return nil, u, coreI18n.AuthPasswordIncorrect, xerr.BadRequest(coreI18n.AuthPasswordIncorrect)
	}
	roles, err := d.RolesOfUser(ctx, u.ID)
	if err != nil {
		return nil, u, xerr.AsError(err).Message, err
	}
	if len(roles.Codes) == 0 {
		return nil, u, coreI18n.AuthNoActiveRole, xerr.Forbidden(coreI18n.AuthNoActiveRole)
	}
	if u.IPWhitelistEnabled == 1 && !utils.IPAllowed(req.ClientIP, u.IPWhitelist) {
		return nil, u, coreI18n.AuthIPNotAllowed, xerr.Forbidden(coreI18n.AuthIPNotAllowed)
	}
	// 如果ctx客户端IP为空，则设置ctx客户端IP
	if ctxdata.ClientIPFromCtx(ctx) == "" && req.ClientIP != "" {
		ctx = ctxdata.WithClientIP(ctx, req.ClientIP)
	}
	// 只在分站登录签发前检查后台维护；用户已经读取，若随后被踢线，其旧Salt签出的Token仍会失效。
	if err := d.CheckMaintenanceLogin(ctx, strVal(u.OperatorCode)); err != nil {
		return nil, u, xerr.AsError(err).Message, err
	}
	tok, err := d.SignTokenPair(ctx, u, roles.Codes)
	if err != nil {
		return nil, u, xerr.AsError(err).Message, err
	}
	// 更新用户登录信息
	d.touchLogin(ctx, u, req.ClientIP)
	return &LoginResult{Token: tok, User: toPublic(u, roles)}, u, "", nil
}

// writeLoginLog 写入登录日志
func (d *Deps) writeLoginLog(ctx context.Context, req LoginReq, u *model.User, ok bool, reason string) {
	if d == nil || d.Client == nil {
		return
	}
	username := req.Username
	if username == "" {
		username = "-"
	}
	username = clip(username, 64)
	ip := req.ClientIP
	if net.ParseIP(ip) == nil {
		ip = "0.0.0.0"
	}
	ua := clip(req.UserAgent, 1000)
	c := d.Client.LoginLog.Create().
		SetUsername(username).
		SetLoginIP(ip).
		SetLoginAt(time.Now())
	if ok {
		c.SetLoginResult(model.LoginResultSuccess)
	} else {
		c.SetLoginResult(model.LoginResultFail)
		if reason != "" {
			c.SetFailureReason(clip(reason, 255))
		}
	}
	if u != nil {
		c.SetUserID(u.ID)
	}
	if ua != "" {
		c.SetUserAgent(ua)
	}
	if err := c.Exec(ctx); err != nil {
		logx.Errorf("write login log: %v", err)
	}
}

// clip 裁剪字符串
func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return s[:n]
}

// loginUser 登录用户
func (d *Deps) loginUser(ctx context.Context, req LoginReq) (*model.User, error) {
	q := d.Client.User.Query().Where(user.DeletedAtIsNil(), user.UsernameEqualFold(req.Username))
	if d.Mode != ModeOn {
		row, err := q.Where(user.OperatorCodeIsNil()).Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, xerr.NotFound(coreI18n.AuthPasswordIncorrect)
			}
			return nil, err
		}
		return userFromEnt(row), nil
	}

	row, err := q.Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.Unauthorized(coreI18n.AuthPasswordIncorrect)
		}
		return nil, err
	}
	return userFromEnt(row), nil
}

// touchLogin 更新用户登录信息
func (d *Deps) touchLogin(ctx context.Context, u *model.User, ip string) {
	upd := d.Client.User.UpdateOneID(u.ID).SetLastLoginAt(time.Now())
	if parsed := net.ParseIP(ip); parsed != nil {
		upd.SetLastLoginIP(parsed.String())
	}
	_ = upd.Exec(ctx)
}

// Refresh 刷新Token
func (d *Deps) Refresh(ctx context.Context, req RefreshReq) (*LoginResult, error) {
	raw := jwt.StripBearer(req.RefreshToken)
	c, err := jwt.ParseTyped(d.JWTRefreshSecret, raw, ctxdata.TokenTypeRefresh)
	if err != nil {
		return nil, xerr.Unauthorized(coreI18n.Unauthorized)
	}
	if d.TokenBlacklisted(ctx, raw) {
		return nil, xerr.Unauthorized(coreI18n.Unauthorized)
	}
	if err := d.checkTokenClientIP(ctx, c); err != nil {
		return nil, err
	}
	u, roles, err := d.sessionFromClaims(ctx, c)
	if err != nil {
		return nil, err
	}
	// 刷新也会签发新Token，须复用登录的维护检查，不能在批量踢线尚未完成时继续续期。
	if err := d.CheckMaintenanceLogin(ctx, strVal(u.OperatorCode)); err != nil {
		return nil, err
	}
	tok, err := d.SignTokenPair(ctx, u, roles.Codes)
	if err != nil {
		return nil, err
	}
	exp := int64(0)
	if c.ExpiresAt != nil {
		exp = c.ExpiresAt.Unix()
	}
	_ = d.BlacklistToken(ctx, raw, exp)
	return &LoginResult{Token: tok, User: toPublic(u, roles)}, nil
}
