package auth

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/logic"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"
	"oa.98ent.com/p9/log-center/sdk"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *LoginLogic) Login(in *core.LoginReq) (*core.LoginResp, error) {
	started := time.Now()
	res, err := l.svcCtx.Deps.Login(l.ctx, service.LoginReq{
		Username: in.Username, Password: in.Password, OperatorCode: in.OperatorCode, ClientIP: in.ClientIp, UserAgent: in.UserAgent,
	})
	l.reportLogin(in, res, started, err)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return logic.ToLoginResp(res), nil
}

func (l *LoginLogic) reportLogin(in *core.LoginReq, res *service.LoginResult, started time.Time, businessErr error) {
	if l.svcCtx.LogCenterRpc == nil {
		return
	}
	account := strings.TrimSpace(in.GetUsername())
	if account == "" {
		return
	}
	platform := l.svcCtx.Deps.Mode != service.ModeOn
	site := strings.TrimSpace(in.GetOperatorCode())
	const passwordLoginType int32 = 1
	login := audit.Login{Account: account, SubjectType: "admin", LoginType: passwordLoginType}
	if res != nil {
		login.ActorID = strconv.FormatInt(res.User.ID, 10)
		login.ActorAccount = res.User.Username
		login.ActorType = "admin"
		if res.User.OperatorCode != nil {
			site = *res.User.OperatorCode
		}
	}
	if !platform && site == "" {
		return
	}
	ip := net.ParseIP(ctxdata.ClientIPFromCtx(l.ctx))
	if ip == nil {
		ip = net.ParseIP(in.GetClientIp())
	}
	claims := &ctxdata.Claims{IsPlatform: platform, OperatorCode: site}
	if ip != nil {
		claims.ClientIP = ip.String()
	}
	ctx := ctxdata.WithLocalClaims(l.ctx, claims)
	ctx = sdk.WithEventContext(ctx, sdk.EventContext{UserAgent: in.GetUserAgent()})
	event := audit.Event{ActionKey: "admin.login", StartedAt: started}
	if err := audit.ReportLoginResult(ctx, l.svcCtx.LogCenterRpc, event, login, businessErr); err != nil {
		l.Errorf("audit login report failed: %v", err)
	}
}
