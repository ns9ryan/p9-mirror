// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"context"
	"sync"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"

	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	"oa.98ent.com/p9/operator-message/api/internal/catalog"
	"oa.98ent.com/p9/operator-message/api/internal/config"
	"oa.98ent.com/p9/operator-message/api/internal/connection"
	"oa.98ent.com/p9/operator-message/api/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
	"oa.98ent.com/p9/operator-message/rpc/client/inboxservice"
	"oa.98ent.com/p9/operator-message/rpc/client/membernoticeservice"
)

type ServiceContext struct {
	Config          config.Config                           // 当前API及通知配置。
	CoreRpc         coreclient.Core                         // 本站登录及权限检查。
	InboxRpc        inboxservice.InboxService               // 只通过RPC查询通知和标记已读。
	MemberNoticeRpc membernoticeservice.MemberNoticeService // 会员通知创建、收件及个人状态，不负责MQTT。
	MemberRpc       member.Member                           // 当前分站CRM会员查询，不能用于会员登录认证。
	Events          *redis.Client                           // 每个API实例独立订阅，不访问PG。
	Connections     *connection.Manager                     // 按分站和管理员区分在线连接。
	MemberMQTT      *membermqtt.Manager                     // 只管理会员订阅凭据，不发送通知或操作数据库。
	clients         []*grpc.ClientConn                      // 退出时关闭本次创建的RPC连接。
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 仅校验管理配置，不连接Broker；错误只停用会员凭据，保留原有API及RPC初始化顺序。
	memberMQTT, err := membermqtt.New(c.MemberMQTT)
	if err != nil {
		logx.Errorw("会员MQTT管理配置无效，凭据接口停用；API继续启动", logx.Field("error", err))
	}
	// 只初始化配置、可选Redis客户端和内存WS管理器；后台订阅由StartEvents启动。
	service := &ServiceContext{
		Config:      c,                                    // 保存已加载配置。
		Events:      noticeevent.NewClient(c.NoticeRedis), // 不进行阻塞连接检查。
		Connections: connection.NewManager(),              // 不接入后端/ws/notice。
		MemberMQTT:  memberMQTT,                           // StartEvents 启动管理连接，仅旧模式由 API 定期清理账号。
	}
	// 各下游分别创建非阻塞客户端，缺一项只影响对应请求，不替其他客户端增加依赖。
	if client := service.newRPC(c.CoreRpc); client != nil {
		service.CoreRpc = coreclient.NewCore(client)
	}
	if client := service.newRPC(c.MessageRpc); client != nil {
		service.InboxRpc = inboxservice.NewInboxService(client)
		service.MemberNoticeRpc = membernoticeservice.NewMemberNoticeService(client) // 共用消息RPC连接，处理会员通知请求。
	}
	if client := service.newRPC(c.CrmRpc); client != nil {
		service.MemberRpc = member.NewMember(client) // 可选、非阻塞，不在启动阶段检查会员或等待CRM。
	}
	return service
}

// newRPC 仅接受独立直连配置，缺配置或创建失败不阻止API监听，真实调用返回不可用。
func (s *ServiceContext) newRPC(value *zrpc.RpcClientConf) zrpc.Client {
	if value == nil {
		return nil
	}
	conf := *value // 复制连接配置后强制非阻塞，不修改调用方传入的配置对象。
	if len(conf.Endpoints) == 0 || conf.Target != "" || len(conf.Etcd.Hosts) != 0 {
		logx.Error("通知API的RPC须配置Endpoints直连，客户端未创建")
		return nil
	}
	conf.NonBlock = true
	client, err := zrpc.NewClient(conf)
	if err != nil {
		logx.Errorw("通知API的RPC客户端创建失败，相关请求暂不可用", logx.Field("error", err))
		return nil
	}
	s.clients = append(s.clients, client.Conn()) // 登记连接供退出时关闭，不在这里发送认证或收件请求。
	return client
}

// StartEvents 后台订阅 Redis、登记通知目录并管理会员 MQTT 凭据，不阻塞 HTTP。
// 目录和MQTT各自按配置限制重试；退出先取消并等待后台，再关闭Redis与RPC。
func (s *ServiceContext) StartEvents() func() {
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		// 订阅本环境的Redis频道，将事件交内存连接管理器按分站分发，不轮询PG。
		noticeevent.Subscribe(ctx, s.Events, s.Config.NoticeRedis.Channel, s.Connections.Publish)
	}()
	workers.Add(1)
	go func() {
		defer workers.Done()
		catalog.Register(ctx, s.CoreRpc, s.Config.CatalogRegister) // 按配置登记本站目录，不执行请求认证。
	}()
	if s.MemberMQTT != nil {
		workers.Add(1)
		go func() {
			defer workers.Done()
			s.MemberMQTT.Run(ctx) // 管理连接故障影响签发和退出确认，服务退出时取消重连。
		}()
	}
	return sync.OnceFunc(func() {
		// 先通知后台退出并关闭前端WS，再等待后台结束，最后释放下游连接。
		cancel()
		s.Connections.Close()
		workers.Wait()
		if s.Events != nil {
			_ = s.Events.Close()
		}
		for _, client := range s.clients {
			_ = client.Close()
		}
	})
}
