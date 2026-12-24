package config

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

// TestLoadKafkaConf 验证 RPC 原有 YAML 配置能加载到共享配置结构
func TestLoadKafkaConf(t *testing.T) {
	const data = `
Name: game-order-rpc
ListenOn: 127.0.0.1:39010

DatabaseConf:
  Host: localhost
  Port: 5432
  DBName: p9_operator
  Username: test
  Password: test
  SSLMode: disable

KafkaConf:
  Brokers:
    - localhost:9092
  Topic: p9-game-order-events
  ExpectedPartitions: 2
  SASL:
    Enabled: true
    Mechanism: SCRAM-SHA-512
    Username: test
    Password: test
`

	// 加载 RPC 配置
	var c Config
	if err := conf.LoadFromYamlBytes([]byte(data), &c); err != nil {
		t.Fatal(err)
	}

	// 验证 Kafka 公共配置
	k := c.KafkaConf
	if len(k.Brokers) != 1 || k.Brokers[0] != "localhost:9092" {
		t.Fatal("unexpected Kafka brokers")
	}

	if k.Topic != "p9-game-order-events" || k.ExpectedPartitions != 2 {
		t.Fatal("unexpected Kafka topic configuration")
	}

	// 验证 SASL 认证配置
	auth := k.SASL
	if !auth.Enabled || auth.Mechanism != "SCRAM-SHA-512" || auth.Username != "test" || auth.Password != "test" {
		t.Fatal("unexpected SASL configuration")
	}
}
