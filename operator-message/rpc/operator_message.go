package main

import (
	"flag"
	"fmt"

	"oa.98ent.com/p9/operator-message/rpc/internal/config"
	inboxserviceServer "oa.98ent.com/p9/operator-message/rpc/internal/server/inboxservice"
	membernoticeserviceServer "oa.98ent.com/p9/operator-message/rpc/internal/server/membernoticeservice"
	noticeserviceServer "oa.98ent.com/p9/operator-message/rpc/internal/server/noticeservice"
	pingserviceServer "oa.98ent.com/p9/operator-message/rpc/internal/server/pingservice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/operator_message.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)
	// 初始化本服务数据库及可选Redis客户端，随后沿用迁移入口；没有前端登录或目录登记RPC。
	ctx := svc.NewServiceContext(c)
	defer ctx.DB.Close()
	if ctx.Events != nil {
		defer ctx.Events.Close() // 退出时释放Redis连接，不改变原迁移顺序。
	}
	ctx.MustMigrate() // 本服务通知表迁移成功后才监听RPC，不初始化通知数据。

	// 注册探活、官方通知接收、管理员收件和会员通知创建，注册时不执行保存或查询。
	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		operatormessagerpc.RegisterPingServiceServer(grpcServer, pingserviceServer.NewPingServiceServer(ctx))
		operatormessagerpc.RegisterNoticeServiceServer(grpcServer, noticeserviceServer.NewNoticeServiceServer(ctx))
		operatormessagerpc.RegisterInboxServiceServer(grpcServer, inboxserviceServer.NewInboxServiceServer(ctx))
		operatormessagerpc.RegisterMemberNoticeServiceServer(grpcServer, membernoticeserviceServer.NewMemberNoticeServiceServer(ctx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()

	// 原迁移和RPC构造完成后才启动MQTT后台；Broker离线或认证失败不等待、不退出RPC。
	stopMQTT := ctx.StartMemberMQTT() // 启动连接，并按独立开关扫描到期会员提醒，不等待Broker上线。
	proc.AddWrapUpListener(stopMQTT)  // 退出信号到来时取消连接；defer再次调用也不会重复清理。
	defer stopMQTT()

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
