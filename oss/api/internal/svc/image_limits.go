package svc

import (
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// ImageLimitRedis 图片首次请求才建立可复用客户端，不Ping、不修改原启动依赖和目录登记。
// 连接配置变更需重启；缺少有效配置返回503，运行中Redis故障由图片请求执行本地限流。
func (s *ServiceContext) ImageLimitRedis() *redis.Client {
	s.imageRedisOnce.Do(func() {
		if s.Config.App == nil {
			return
		}
		cfg := s.Config.App.Upload.ImageLimits.Redis
		if strings.TrimSpace(cfg.Address) == "" || cfg.DB < 0 {
			return
		}
		s.imageRedis = redis.NewClient(&redis.Options{
			Addr:                  cfg.Address,  // 复用部署中已有的Redis，不创建服务。
			Username:              cfg.Username, // 可选ACL账号。
			Password:              cfg.Password, // 不记录认证凭据。
			DB:                    cfg.DB,       // 同实例的逻辑库。
			MaxRetries:            -1,           // 禁止超时重试重复扣额度。
			DialTimeout:           time.Second,  // 连接最多等待1秒。
			ReadTimeout:           time.Second,  // 读响应最多等待1秒。
			WriteTimeout:          time.Second,  // 写请求最多等待1秒。
			ContextTimeoutEnabled: true,         // 遵循计数操作2秒上下文。
			PoolSize:              20,           // 复用有限连接，避免每个上传创建连接池。
		})
	})
	return s.imageRedis
}
