package config

import (
	pkgconfig "oa.98ent.com/p9/game-connector/pkg/config"

	"github.com/zeromicro/go-zero/zrpc"
)

// Config is the rpc yaml (etc/game_connector.yaml). Business settings (postgres, redis, jwt, cache, pem
// keys) are not here: they live in etcd, found through ConfigCenter, and hot reload.
type Config struct {
	// Listener, timeout and mode. Leave RpcServerConf.Etcd empty: zrpc's own registration uses a different key
	// layout than the platform's discovery (see registerInEtcd in game_connector.go).
	zrpc.RpcServerConf

	// ConfigCenter is where the etcd business config is. ETCD_ENDPOINTS / ETCD_CONFIG_KEY override it.
	ConfigCenter pkgconfig.ConfigCenter

	// gRPC connection parameters (the legacy etcd grpc/server keys keep_alive_time etc.).
	KeepAliveTime    string `json:",default=2m"`  // server keepalive ping interval
	KeepAliveTimeout string `json:",default=20s"` // keepalive ack timeout
	MaxReceiveSize   int    `json:",optional"`    // bytes, 0 = gRPC default
	MaxSendSize      int    `json:",optional"`    // bytes, 0 = gRPC default
}
