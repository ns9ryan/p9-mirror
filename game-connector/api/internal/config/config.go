package config

import (
	pkgconfig "oa.98ent.com/p9/game-connector/pkg/config"

	"github.com/zeromicro/go-zero/rest"
)

// Config is the api yaml (etc/game_connector.yaml). Business settings (postgres, redis, jwt, cache, pem
// keys) are not here: they live in etcd, found through ConfigCenter, and hot reload.
type Config struct {
	rest.RestConf // listener, timeout, body limit, mode

	// ConfigCenter is where the etcd business config is. ETCD_ENDPOINTS / ETCD_CONFIG_KEY override it.
	ConfigCenter pkgconfig.ConfigCenter
}
