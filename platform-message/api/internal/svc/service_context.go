// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"context"
	"sync"

	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/platform-message/api/internal/catalog"
	"oa.98ent.com/p9/platform-message/api/internal/config"
	"oa.98ent.com/p9/platform-message/rpc/client/noticeservice"
	"oa.98ent.com/p9/platform-message/rpc/client/pingservice"
	"oa.98ent.com/p9/platform-operator/rpc/client/operatorservice"
)

type ServiceContext struct {
	Config      config.Config
	PingService pingservice.PingService
	NoticeRpc   noticeservice.NoticeService     // 创建通知和投递记录。
	CoreRpc     coreclient.Core                 // 校验总站令牌和接口权限。
	OperatorRpc operatorservice.OperatorService // 查询接收分站。
}

// StartCatalog 后台登记通知目录，不等待Core上线；退出时取消并等待在途登记结束。
func (s *ServiceContext) StartCatalog() func() {
	// 为目录登记创建独立取消上下文；工作协程在后台执行，不等待Core上线才返回。
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		catalog.Register(ctx, s.CoreRpc, s.Config.CatalogRegister) // 按配置登记总站通知菜单、接口及翻译。
	}()
	return sync.OnceFunc(func() {
		// 停止函数可重复调用，但只取消一次，并等待在途登记结束，避免退出后继续写目录。
		cancel()
		workers.Wait()
	})
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 新增客户端非阻塞连接，下游离线时由请求返回错误；缺少连接配置时启动失败。
	c.CoreRpc.NonBlock = true
	c.PlatformOperatorRpc.NonBlock = true
	// 分别创建总站Core、分站资料和消息RPC客户端；构造客户端不等于已发送业务请求。
	coreRpc := zrpc.MustNewClient(c.CoreRpc)
	operatorRpc := zrpc.MustNewClient(c.PlatformOperatorRpc)
	messageRpc := zrpc.MustNewClient(c.PlatformMessageRpc)
	return &ServiceContext{
		Config:      c,
		PingService: pingservice.NewPingService(messageRpc),          // 沿用原消息 RPC 连接配置。
		NoticeRpc:   noticeservice.NewNoticeService(messageRpc),      // 通知创建 RPC。
		CoreRpc:     coreclient.NewCore(coreRpc),                     // 总站身份和权限 RPC。
		OperatorRpc: operatorservice.NewOperatorService(operatorRpc), // 接收分站资料 RPC。
	}
}
