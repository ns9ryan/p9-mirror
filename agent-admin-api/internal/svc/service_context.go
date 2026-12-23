// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/agent-admin-api/internal/config"
	"oa.98ent.com/p9/agent-admin-api/internal/locales"
	"oa.98ent.com/p9/agent-admin-api/internal/middleware"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/common/coreadapt"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
	"oa.98ent.com/p9/operator-base/rpc/client/operatorservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/agentservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/authservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/memberdepositorderservice"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"
)

type ServiceContext struct {
	Config           config.Config
	Trans            *i18n.Translator
	OperatorCoreRpc  coreclient.Core
	OperatorBaseRpc  operatorservice.OperatorService // 分站基础RPC
	AgentAuthRpc     authservice.AuthService
	AgentRpc         agentservice.AgentService
	MemberRpc        member.Member
	MemberDepositRpc memberdepositorderservice.MemberDepositOrderService
	AuditQuery       *sdk.QueryClient
	Jwt              rest.Middleware // CRM JWT，仅菜单等受保护路由使用
	JwtWithoutError  rest.Middleware // CRM JWTWithoutError，不返回错误

	// 钱包业务RPC
	MemberWalletRpc memberwallet.MemberWallet // 会员钱包RPC

}

func NewServiceContext(c config.Config) *ServiceContext {
	// 创建API翻译器
	trans, err := i18n.New(c.I18n, locales.FS)
	logx.Must(err)

	// 创建分站Core RPC客户端
	operatorCoreCli := zrpc.MustNewClient(c.OperatorCoreRpc)
	operatorCoreRpc := coreclient.NewCore(operatorCoreCli)
	// 设置多语言字典加载器
	coreadapt.SetDictLoader(operatorCoreRpc)

	// 创建后台CRM RPC客户端
	crmCli := zrpc.MustNewClient(c.CrmRpc)
	authRpc := authservice.NewAuthService(crmCli)
	agentRpc := agentservice.NewAgentService(crmCli)
	memberRpc := member.NewMember(crmCli)
	memberDepositRpc := memberdepositorderservice.NewMemberDepositOrderService(crmCli)

	walletClient := zrpc.MustNewClient(c.MemberWalletRpc)
	walletRpc := memberwallet.NewMemberWallet(walletClient)

	baseClient := zrpc.MustNewClient(c.OperatorBaseRpc)
	baseRpc := operatorservice.NewOperatorService(baseClient)

	// 创建 Log Center 审计查询客户端（可选，未配置时 AuditQuery 为 nil）
	var auditQuery *sdk.QueryClient
	if c.HasLogCenter() {
		logCenterCli := zrpc.MustNewClient(c.LogCenterRpc)
		auditQuery = sdk.NewQueryClient(logcenter.NewLogCenterClient(logCenterCli.Conn()))
	} else {
		logx.Info("LogCenterRpc not configured, audit query disabled")
	}

	jwtCli := middleware.JwtClient(authRpc)

	return &ServiceContext{
		Config:           c,
		Trans:            trans,
		OperatorCoreRpc:  operatorCoreRpc,
		AgentAuthRpc:     authRpc,
		AgentRpc:         agentRpc,
		MemberRpc:        memberRpc,
		MemberDepositRpc: memberDepositRpc,
		MemberWalletRpc:  walletRpc,
		OperatorBaseRpc:  baseRpc,
		AuditQuery:       auditQuery,
		Jwt:              middleware.NewJwtMiddleware(jwtCli),
		JwtWithoutError:  middleware.NewJwtWithoutErrorMiddleware(jwtCli),
	}
}
