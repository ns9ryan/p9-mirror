package config

import (
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/node-dispatch/pkg/database"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/task"
)

// CallbackConf HTTP回调配置
type CallbackConf struct {
	TaskResultURL string // 任务结果回调地址
	Secret        string // 回调认证密钥
	Timeout       int64  // HTTP请求超时时间, 毫秒
}

type Config struct {
	zrpc.RpcServerConf

	// WebSocket监听地址
	WebSocketListenOn string
	ServiceClients    map[string]string         `json:",optional"` // 兼容旧配置加载，不再用于服务认证。
	ServiceAccounts   []ServiceAccountConf      `json:",optional"` // 服务账号列表；空列表拒绝 /ws/service。
	NoticeDispatch    task.NoticeDispatchConfig `json:",optional"` // 可选通知后台，默认关闭。

	// HTTP回调配置
	Callback CallbackConf

	// 数据库配置
	DatabaseConf database.DatabaseConf
}

// ServiceAccountConf 将连接账号绑定到服务，密码使用 bcrypt 哈希保存。
type ServiceAccountConf struct {
	Username     string // 连接账号，1～64 字节，不能包含空白、冒号或换行。
	PasswordHash string // bcrypt 密码哈希，不填写明文密码。
	ServiceCode  string // 账号绑定的服务：platform-message 或 platform-operator。
}
