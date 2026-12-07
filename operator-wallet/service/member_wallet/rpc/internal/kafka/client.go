package kafka

import (
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// SASLConfig 配置 Kafka SASL 认证
type SASLConfig struct {
	Enabled   bool   `json:",default=false"` // 是否启用 SASL
	Mechanism string `json:",optional"`      // 认证机制
	Username  string `json:",optional"`      // 认证用户名
	Password  string `json:",optional"`      // 认证密码
}

// NewClient 创建统一配置的 Kafka Client, 未启用 SASL 时使用普通 PLAINTEXT 连接
func NewClient(brokers []string, saslConfig SASLConfig, options ...kgo.Opt) (*kgo.Client, error) {
	if len(brokers) == 0 {
		return nil, fmt.Errorf("kafka: empty brokers")
	}

	for _, broker := range brokers {
		if broker == "" || strings.TrimSpace(broker) != broker {
			return nil, fmt.Errorf("kafka: invalid broker address")
		}
	}

	clientOptions := make([]kgo.Opt, 0, len(options)+2)
	clientOptions = append(clientOptions, kgo.SeedBrokers(brokers...))

	// 当前 SASL_PLAINTEXT 不需要配置 TLS
	if saslConfig.Enabled {
		if saslConfig.Username == "" || saslConfig.Password == "" {
			return nil, fmt.Errorf("kafka: SASL username and password are required")
		}

		switch strings.ToUpper(strings.TrimSpace(saslConfig.Mechanism)) {
		case "SCRAM-SHA-512":
			clientOptions = append(clientOptions, kgo.SASL(
				scram.Auth{
					User: saslConfig.Username, // 认证用户名
					Pass: saslConfig.Password, // 认证密码
				}.AsSha512Mechanism(),
			))

		default:
			return nil, fmt.Errorf("kafka: unsupported SASL mechanism %q", saslConfig.Mechanism)
		}
	}

	clientOptions = append(clientOptions, options...)

	client, err := kgo.NewClient(clientOptions...)
	if err != nil {
		return nil, fmt.Errorf("kafka: create client: %w", err)
	}

	return client, nil
}
