// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-message/api/internal/catalog"
	"oa.98ent.com/p9/operator-message/api/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
)

type Config struct {
	rest.RestConf
	CoreRpc         *zrpc.RpcClientConf `json:",optional"` // 本站Core，可选直连、非阻塞；离线请求失败。
	MessageRpc      *zrpc.RpcClientConf `json:",optional"` // 分站消息RPC，不作为API启动条件。
	CrmRpc          *zrpc.RpcClientConf `json:",optional"` // 本站CRM，仅会员通知创建时核对接收人。
	NoticeRedis     noticeevent.Config  `json:",optional"` // 订阅入库提醒，不在启动阶段Ping。
	NoticeSocket    SocketConfig        `json:",optional"` // WS来源和Cookie设置。
	CatalogRegister catalog.Config      `json:",optional"` // 权限目录登记次数及间隔。
	MemberMQTT      membermqtt.Config   `json:",optional"` // 管理签名凭据或旧版会员账号，配置错误不阻止 HTTP 监听。
}

// SocketConfig 默认仅允许同源，Cookie只发送给当前主机的通知路径。
type SocketConfig struct {
	InsecureCookie bool     `json:",optional"` // 默认false使用Secure；仅纯HTTP隔离测试设true。
	AllowedOrigins []string `json:",optional"` // 额外允许的完整http/https Origin，不支持通配符。
}
