// 本文件负责摄取模式、连接池和批处理配置。
package config

import (
	"fmt"
	"net"
	"time"

	"oa.98ent.com/p9/log-center/internal/dbpool"
)

// MongoDBConf 集中管理审计事件库的连接、认证和连接池。
type MongoDBConf struct {
	URI      string              `json:",optional"`
	Database string              `json:",default=log_center"`
	Auth     MongoAuthConf       `json:",optional"`
	Pool     *dbpool.MongoConfig `json:",optional"`
}

// DorisConf 集中管理分析库的补写连接、认证和连接池。
type DorisConf struct {
	DSN  string         `json:",optional"`
	Auth Credentials    `json:",optional"`
	Pool *dbpool.Config `json:",optional"`
}

// IngestConf 按服务组织摄取依赖及批处理参数。
type IngestConf struct {
	MongoDB          MongoDBConf   `json:",optional"`
	Doris            DorisConf     `json:",optional"`
	Mode             string        `json:",optional"`
	BatchSize        int           `json:",default=100"`
	FlushInterval    time.Duration `json:",default=250ms"`
	OperationTimeout time.Duration `json:",default=10s"`
	ShutdownTimeout  time.Duration `json:",default=30s"`
	RetryDelay       time.Duration `json:",default=200ms"`
	MaxRetryDelay    time.Duration `json:",default=5s"`
	CatalogTTL       time.Duration `json:",default=30s"`
	EnrichmentFile   string        `json:",optional"`
	Memory           MemoryConf    `json:",optional"`
	Kafka            KafkaConf     `json:",optional"`
}

type MemoryConf struct {
	QueueCapacity int `json:",default=10000"`
}

type KafkaConf struct {
	Auth               KafkaAuthConf `json:",optional"`
	Brokers            []string      `json:",optional"`
	Topic              string        `json:",default=log-center.audit-events.v1"`
	GroupID            string        `json:",default=log-center-dual-v1"`
	PublishTimeout     time.Duration `json:",default=3s"`
	PublishConcurrency int           `json:",default=32"`
}

// Validate 检查摄取模式、批处理和连接配置。
func (c IngestConf) Validate(enabled bool) error {
	if c.Mode == "" && !enabled {
		return nil
	}
	if enabled {
		if err := c.MongoDB.PoolSettings().Validate(); err != nil {
			return fmt.Errorf("Ingest.MongoDB.Pool: %w", err)
		}
	}
	if c.Mode != "memory" && c.Mode != "kafka" {
		return fmt.Errorf("Ingest.Mode must be memory or kafka, got %q", c.Mode)
	}
	if c.BatchSize < 1 || c.BatchSize > 500 || c.FlushInterval <= 0 || c.OperationTimeout <= 0 ||
		c.ShutdownTimeout <= 0 || c.RetryDelay <= 0 || c.MaxRetryDelay < c.RetryDelay || c.CatalogTTL <= 0 {
		return fmt.Errorf("invalid ingest batch size, timing, or retry settings")
	}
	if c.Mode == "memory" && c.Memory.QueueCapacity < 1 {
		return fmt.Errorf("Ingest.Memory.QueueCapacity must be positive")
	}
	if c.Mode == "kafka" {
		k := c.Kafka
		if len(k.Brokers) == 0 || k.Topic == "" || k.GroupID == "" ||
			k.PublishTimeout <= 0 || k.PublishConcurrency < 1 {
			return fmt.Errorf("invalid Ingest.Kafka settings")
		}
		for _, broker := range k.Brokers {
			if host, port, err := net.SplitHostPort(broker); err != nil || host == "" || port == "" {
				return fmt.Errorf("invalid Kafka broker address %q", broker)
			}
		}
	}
	return nil
}

// PoolSettings 为尚未配置连接池的部署提供默认值。
func (c MongoDBConf) PoolSettings() dbpool.MongoConfig {
	if c.Pool == nil {
		return dbpool.MongoConfig{MaxPoolSize: 20, MinPoolSize: 2, MaxConnIdleTime: 5 * time.Minute}
	}
	return *c.Pool
}

// PoolSettings 为未配置 Doris 补写连接池的部署保留原来的默认连接数。
func (c DorisConf) PoolSettings() dbpool.Config {
	if c.Pool == nil {
		return dbpool.Config{MaxOpenConns: 2, MaxIdleConns: 2}
	}
	return *c.Pool
}
