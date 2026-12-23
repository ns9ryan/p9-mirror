package config

import (
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-message/pkg/database"
	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
	"oa.98ent.com/p9/operator-message/rpc/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/rpc/internal/membersender"
)

type Config struct {
	zrpc.RpcServerConf
	DatabaseConf     database.DatabaseConf // 当前分站数据库，启动检查失败只停止本服务。
	NoticeSecretHash string                `json:",optional"` // agent保存通知的服务密钥SHA-256，所有分站共用；空值拒绝接收。
	NoticeRedis      noticeevent.Config    `json:",optional"` // 仅发布入库提醒，Redis故障不改变保存结果。
	MemberMQTT       membermqtt.Config     `json:",optional"` // 可选会员提醒连接，配置错误或Broker离线不阻止RPC监听。
	MemberSender     membersender.Config   `json:",optional"` // 可选会员发送后台，次数及间隔独立于MQTT连接重试。
	EventClients     []EventClient         `json:",optional"` // 自动通知来源及分站授权，缺配置只拒绝SubmitEvent，不影响启动。
}

// EventClient 核对业务来源凭据及分站授权；事件及参数统一由membernotice模板定义校验。
type EventClient struct {
	SourceCode    string   // 请求中的业务来源编码，配置重复时拒绝该来源请求。
	Secret        string   // 独立随机业务密钥，两端通过x-notice-secret对应，不使用登录Token。
	OperatorCodes []string // 明确允许的分站编码，不支持通配符或空值放行。
}
