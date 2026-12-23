// 本文件负责MongoDB 连接池配置和参数校验。
package dbpool

import (
	"errors"
	"time"
)

// MongoConfig 控制单个 MongoDB Client 到每个服务节点的连接池。
type MongoConfig struct {
	MaxPoolSize     uint64        `json:",default=20"`
	MinPoolSize     uint64        `json:",default=2"`
	MaxConnIdleTime time.Duration `json:",default=5m"`
}

// Validate 校验 MongoDB 连接池大小与空闲时限。
func (c MongoConfig) Validate() error {
	if c.MaxPoolSize == 0 || c.MinPoolSize > c.MaxPoolSize || c.MaxConnIdleTime <= 0 {
		return errors.New("MongoDB pool requires MaxPoolSize > 0, MinPoolSize <= MaxPoolSize, and MaxConnIdleTime > 0")
	}
	return nil
}
