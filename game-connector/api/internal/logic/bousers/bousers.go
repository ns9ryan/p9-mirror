// Package bousers is the back-office admin login and logout.
package bousers

import (
	"context"
	"errors"
	"net/mail"

	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/pkg/adminauth"
	"oa.98ent.com/p9/game-connector/pkg/bo"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"
)

// LoginData is the "data" of a successful login. It also asks bo.Handler to set the
// x-jwt-token response header, which the legacy gateway did too.
type LoginData struct {
	XjwtToken string `json:"x_jwt_token"`
}

func (d LoginData) ResponseHeaders() map[string]string {
	return map[string]string{"x-jwt-token": d.XjwtToken}
}

type LoginLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

// Login checks the email and password and issues a token, answering exactly as the legacy gateway:
// a wrong password is code 10002 "username or password error"; an unknown email (or a database
// failure) is code 10005 with the lookup error's text, "record not found" for a missing account.
func (l *LoginLogic) Login(req *types.UserLoginReq) (any, error) {
	if a, err := mail.ParseAddress(req.Email); err != nil || a.Address != req.Email || len(req.Password) < 8 {
		return nil, bo.Fail(bo.CodeBodyBind, "invalid email or password format")
	}

	u, err := l.svcCtx.Admins.FindOneByEmail(l.ctx, req.Email)
	switch {
	case vendordb.IsNotFound(err):
		l.Errorf("[bo] admin login: no such account")
		return nil, bo.Fail(bo.CodeUser, "record not found")
	case err != nil:
		l.Errorf("[bo] admin lookup failed: %v", err)
		return nil, bo.Fail(bo.CodeUser, "%v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)) != nil {
		l.Errorf("[bo] admin login: wrong password")
		return nil, bo.Fail(bo.CodeParam, "username or password error")
	}

	tok, err := l.svcCtx.AdminAuth.Issue(u.ID, middleware.UserAgentFrom(l.ctx))
	if errors.Is(err, adminauth.ErrNotConfigured) {
		l.Errorf("[bo] login refused: no jwt secret configured in etcd")
		return nil, bo.Fail(bo.CodeInternal, "admin auth is not configured")
	}
	if err != nil {
		l.Errorf("[bo] token signing failed: %v", err)
		return nil, bo.Fail(bo.CodeBodyBind, "system error")
	}
	return LoginData{XjwtToken: tok}, nil
}

type LogoutLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogoutLogic {
	return &LogoutLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

// Logout revokes the caller's token until it would have expired.
func (l *LogoutLogic) Logout(req *types.UserLogoutReq) (any, error) {
	tok := req.Credential.Token
	if tok == "" {
		return nil, bo.Fail(bo.CodeToken, "token is required")
	}
	claims, err := l.svcCtx.AdminAuth.Verify(l.ctx, tok)
	if err != nil {
		return nil, bo.Fail(bo.CodeToken, "invalid token: %v", err)
	}
	if err := l.svcCtx.AdminAuth.Revoke(l.ctx, tok, claims.ExpiresAt.Time); err != nil {
		l.Errorf("[bo] logout failed: %v", err)
		return nil, bo.Fail(bo.CodeToken, "failed to logout: %v", err)
	}
	return nil, nil
}
