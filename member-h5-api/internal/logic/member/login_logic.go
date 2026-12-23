// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package member

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LoginLogic) Login(req *types.MemberLoginRequest) (resp *types.MemberLoginResponse, err error) {
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	if operatorCode == "" {
		l.Errorf("missing operator code")
		return nil, status.Error(
			codes.InvalidArgument,
			"missing operator code",
		)
	}
	// 1. 分站状态验证：检查分站是否启用（第 4 步）
	regConfig, err := GetSiteRegisterConfig(l.svcCtx, operatorCode)
	if err != nil {
		return nil, err
	}

	// 分站状态: 1=正常, 2=暂停, 3=关闭
	if regConfig.OperatorStatus != 1 {
		l.Errorf("分站状态异常: %d", regConfig.OperatorStatus)
		return nil, status.Error(
			codes.Unavailable,
			fmt.Sprintf("registration service unavailable: site status is %d", regConfig.OperatorStatus),
		)
	}
	// 参数验证
	account := strings.TrimSpace(req.Account)
	plainPassword := strings.TrimSpace(req.Password)

	l.Infof("[Login] account=%s", account)

	if account == "" || plainPassword == "" {
		l.Errorf("[Login] missing required fields: account=%s", account)
		return nil, xerr.BadRequest("account and password are required")
	}

	loginReq := &memberpb.MemberLoginRequest{
		Account:  account,
		Password: plainPassword,
	}

	l.Infof("[Login] calling RPC MemberLogin for account=%s, operatorCode=%s", account, operatorCode)
	loginResp, err := l.svcCtx.OperatorMemberRpc.MemberLogin(l.ctx, loginReq)
	if err != nil {
		l.Errorf("[Login] RPC MemberLogin failed: %v", err)
		return nil, err
	}

	l.Infof("[Login] login successful: memberId=%d, account=%s", loginResp.Member.Id, loginResp.Member.Account)

	// 转换响应
	phone := ""
	if loginResp.Member.Phone != nil {
		phone = *loginResp.Member.Phone
	}
	email := ""
	if loginResp.Member.Email != nil {
		email = *loginResp.Member.Email
	}

	return &types.MemberLoginResponse{
		Token: types.MemberTokenInfo{
			AccessToken:   loginResp.Token.AccessToken,
			RefreshToken:  loginResp.Token.RefreshToken,
			Expire:        loginResp.Token.Expire,
			RefreshExpire: loginResp.Token.RefreshExpire,
		},
		Member: types.MemberPublic{
			Id:             loginResp.Member.Id,
			Account:        loginResp.Member.Account,
			Code:           loginResp.Member.Code,
			Nickname:       loginResp.Member.Nickname,
			Status:         loginResp.Member.Status,
			OperatorCode:   loginResp.Member.OperatorCode,
			CreatedAt:      loginResp.Member.CreatedAt,
			LastLoginAt:    loginResp.Member.LastLoginAt,
			Phone:          phone,
			Email:          email,
			MemberGlobalId: loginResp.Member.MemberGlobalId,
		},
	}, nil
}
