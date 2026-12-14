package authservicelogic

import (
	"context"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/authpb"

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

// Login 登录
func (l *LoginLogic) Login(in *authpb.LoginReq) (*authpb.LoginResp, error) {
	started := time.Now()
	resp, err := l.svcCtx.Auth.Login(l.ctx, in)
	l.reportLogin(in, resp.GetUser(), started, err)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}

func (l *LoginLogic) reportLogin(in *authpb.LoginReq, user *authpb.UserPublic, started time.Time, businessErr error) {
	account := strings.TrimSpace(in.GetAccount())
	site := strings.TrimSpace(in.GetOperatorCode())
	if account == "" || site == "" {
		return
	}
	login := audit.Login{Account: account, SubjectType: "agent", LoginType: in.GetLoginType()}
	if user != nil {
		site = user.GetOperatorCode()
		login.ActorID = strconv.FormatInt(user.GetId(), 10)
		login.ActorAccount = user.GetAccount()
		login.ActorType = "agent"
	}
	// Authentication supplies the actor. Retain network metadata without inheriting a caller identity.
	ctx := ctxdata.WithLocalClaims(l.ctx, &ctxdata.Claims{
		OperatorCode: site,
		ClientIP:     ctxdata.ClientIPFromCtx(l.ctx),
	})
	event := audit.Event{ActionKey: "agent.login", StartedAt: started}
	if err := audit.ReportLoginResult(ctx, l.svcCtx.LogCenterRpc, event, login, businessErr); err != nil {
		l.Errorf("audit login report failed: %v", err)
	}
}
