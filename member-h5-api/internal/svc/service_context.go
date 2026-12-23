package svc

import (
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/integration/rpc/integrationclient"
	"oa.98ent.com/p9/member-h5-api/internal/config"
	"oa.98ent.com/p9/member-h5-api/internal/registration"
	"oa.98ent.com/p9/operator-base/rpc/client/operatorservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/agentservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc"
	"oa.98ent.com/p9/operator-game/rpc/client/gamehomepagelayoutservice"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"
)

// ServiceContext 保存 H5 API 的配置和各接口共享的依赖。
type ServiceContext struct {
	Config config.Config
	// 会员注册并发控制
	MemberRegistrationGate *registration.Gate
	OperatorBaseRpc        operatorservice.OperatorService
	OperatorMemberRpc      crmrpc.MemberClient
	OperatorAgentRpc       crmrpc.AgentServiceClient
	OperatorWalletRpc      memberwallet.MemberWallet
	OperatorGameRpc        gamehomepagelayoutservice.GameHomepageLayoutService
	IntegrationRpc         integrationclient.Integration
	// CoreRpc                coreclient.Core
}

// NewServiceContext 初始化 RPC 客户端和会员注册队列，并启动队列工作协程。
func NewServiceContext(c config.Config) (*ServiceContext, error) {
	// 注册请求包含明文密码，关闭该 RPC 的请求内容日志。
	zrpc.DontLogClientContentForMethod(crmrpc.Member_Register_FullMethodName)
	crmClient, err := zrpc.NewClient(c.CrmRpc)
	if err != nil {
		return nil, err
	}

	operatorBaseClient, err := zrpc.NewClient(c.OperatorBaseRpc)
	if err != nil {
		return nil, err
	}
	walletClient := zrpc.MustNewClient(c.OperatorWalletRpc)
	operatorGameClient, err := zrpc.NewClient(c.OperatorGameRpc)
	if err != nil {
		return nil, err
	}
	integrationClient, err := zrpc.NewClient(c.IntegrationRpc)
	if err != nil {
		return nil, err
	}
	// coreClient, err := zrpc.NewClient(c.CoreRpc)
	// if err != nil {
	// 	return nil, err
	// }
	gate, err := registration.NewGate(registration.GateConfig{
		RateLimit:     30,
		Burst:         60,
		MaxConcurrent: 50,
		WaitTimeout:   time.Second,
	})
	if err != nil {
		panic(err)
	}

	return &ServiceContext{
		Config:                 c,
		MemberRegistrationGate: gate,
		OperatorBaseRpc:        operatorservice.NewOperatorService(operatorBaseClient),
		OperatorMemberRpc:      member.NewMember(crmClient),
		OperatorAgentRpc:       agentservice.NewAgentService(crmClient),
		OperatorWalletRpc:      memberwallet.NewMemberWallet(walletClient),
		OperatorGameRpc:        gamehomepagelayoutservice.NewGameHomepageLayoutService(operatorGameClient),
		IntegrationRpc:         integrationclient.NewIntegration(integrationClient),
		// CoreRpc:                coreclient.NewCore(coreClient),
	}, nil
}
