// 本文件负责可选的服务认证。错误信息只包含配置项名称，不包含凭据。
package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/segmentio/kafka-go/sasl"
	"github.com/segmentio/kafka-go/sasl/plain"
	"github.com/segmentio/kafka-go/sasl/scram"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Credentials 沿用 go-zero Etcd 的 User、Pass 命名。两项都为空时不注入凭据。
type Credentials struct {
	User string `json:",optional"`
	Pass string `json:",optional"`
}

// MongoAuthConf 的 AuthSource 是用户所在的认证库，独立于业务库。
type MongoAuthConf struct {
	Credentials
	AuthSource string `json:",optional"`
}

// KafkaAuthConf 只在配置账号后启用 SASL。
type KafkaAuthConf struct {
	Credentials
	Mechanism string `json:",optional"`
}

// validatePair 拒绝不完整的凭据，避免配置错误时静默降级为匿名连接。
func (c Credentials) validatePair(path string) error {
	if (c.User == "") != (c.Pass == "") {
		return fmt.Errorf("%s: configure both User and Pass or leave both empty", path)
	}
	return nil
}

// ValidateAuth 在连接外部服务前检查凭据。Doris 兼容已有的空密码账号。
func (c Config) ValidateAuth() error {
	etcd := Credentials{User: c.Etcd.User, Pass: c.Etcd.Pass}
	if err := etcd.validatePair("Etcd"); err != nil {
		return err
	}
	if c.Reporting.Enabled || c.AuditQuery.Enabled {
		if err := c.Ingest.MongoDB.Auth.validatePair("Ingest.MongoDB.Auth"); err != nil {
			return err
		}
	}
	if !c.Reporting.Enabled {
		return nil
	}
	if c.Ingest.Doris.Auth.User == "" && c.Ingest.Doris.Auth.Pass != "" {
		return errors.New("Ingest.Doris.Auth.Pass requires Ingest.Doris.Auth.User")
	}
	if c.Ingest.Mode == "kafka" {
		return c.Ingest.Kafka.Auth.validatePair("Ingest.Kafka.Auth")
	}
	return nil
}

// ClientOptions 使用驱动的凭据结构，避免特殊字符被当成 URI 分隔符。
// 未指定独立账号时保留旧版 URI 的认证设置。
func (c MongoDBConf) ClientOptions() *options.ClientOptions {
	client := options.Client().ApplyURI(c.URI)
	if auth := c.Auth; auth.User != "" {
		client.SetAuth(options.Credential{
			Username: auth.User, Password: auth.Pass, PasswordSet: true,
			AuthSource: auth.AuthSource,
		})
	}
	return client
}

// ClientOptions 保留 DSN 中的地址和连接选项，独立账号优先于旧版 DSN 凭据。
func (c DorisConf) ClientOptions() (*mysql.Config, error) {
	cfg, err := mysql.ParseDSN(c.DSN)
	if err != nil {
		return nil, errors.New("invalid Doris DSN")
	}
	if c.Auth.User != "" {
		cfg.User, cfg.Passwd = c.Auth.User, c.Auth.Pass
	}
	return cfg, nil
}

// SASLMechanism 为 Topic 管理、生产和消费构造同一套认证机制。
func (c KafkaAuthConf) SASLMechanism() (sasl.Mechanism, error) {
	if c.User == "" {
		return nil, nil
	}
	switch strings.ToUpper(strings.TrimSpace(c.Mechanism)) {
	case "", "SCRAM-SHA-256":
		return scram.Mechanism(scram.SHA256, c.User, c.Pass)
	case "SCRAM-SHA-512":
		return scram.Mechanism(scram.SHA512, c.User, c.Pass)
	case "PLAIN":
		return plain.Mechanism{Username: c.User, Password: c.Pass}, nil
	default:
		return nil, errors.New("unsupported Ingest.Kafka.Auth.Mechanism: use SCRAM-SHA-256, SCRAM-SHA-512 or PLAIN")
	}
}
