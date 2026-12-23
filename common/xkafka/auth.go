package xkafka

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl"
	"github.com/segmentio/kafka-go/sasl/scram"
	"github.com/zeromicro/go-zero/core/logx"
)

// AuthConfig Kafka 认证配置。
// SASL_PLAINTEXT：填 Username/Password，CaFile 留空。
// SASL_SSL / SSL：额外提供 CaFile。
type AuthConfig struct {
	Username string
	Password string
	CaFile   string
}

// buildSASLMechanism 账号密码齐全时使用 SCRAM-SHA-512；否则返回 nil（无 SASL）。
func buildSASLMechanism(username, password string) (sasl.Mechanism, error) {
	if username == "" || password == "" {
		return nil, nil
	}
	mech, err := scram.Mechanism(scram.SHA512, username, password)
	if err != nil {
		return nil, fmt.Errorf("scram-sha-512: %w", err)
	}
	return mech, nil
}

// buildTLSConfig CaFile 非空时加载 CA；为空则返回 nil（不启用 TLS，对应 SASL_PLAINTEXT）。
func buildTLSConfig(caFile string) (*tls.Config, error) {
	if caFile == "" {
		return nil, nil
	}
	caCert, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read ca file %s: %w", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caCert) {
		return nil, fmt.Errorf("append ca certs from %s failed", caFile)
	}
	return &tls.Config{
		RootCAs:            pool,
		InsecureSkipVerify: true, // 与 go-queue/kq 行为一致
		MinVersion:         tls.VersionTLS12,
	}, nil
}

// newDialer 按账号与 CaFile 构造 kafka.Dialer。
// Username+Password → SCRAM-SHA-512；CaFile 为空 → 不加 TLS（不因此跳过 SASL）。
func newDialer(username, password, caFile string) (*kafka.Dialer, error) {
	dialer := &kafka.Dialer{
		Timeout:   dialTimeout,
		DualStack: true,
	}
	// 记录认证配置状态，不打印敏感信息
	logx.Infof(
		"[kafka-debug] building dialer: sasl_enabled=%t, username_configured=%t, password_configured=%t, ca_configured=%t",
		username != "" && password != "",
		username != "",
		password != "",
		caFile != "",
	)
	mech, err := buildSASLMechanism(username, password)
	if err != nil {
		logx.Errorf("[kafka-debug] build SASL mechanism failed: %v", err)
		return nil, err
	}
	if mech != nil {
		dialer.SASLMechanism = mech
		logx.Infof("[kafka-debug] SASL mechanism configured: SCRAM-SHA-512")
	} else {
		logx.Infof("[kafka-debug] SASL disabled")
	}
	tlsCfg, err := buildTLSConfig(caFile)
	if err != nil {
		logx.Errorf("[kafka-debug] build TLS config failed: %v", err)
		return nil, err
	}
	if tlsCfg != nil {
		dialer.TLS = tlsCfg
		logx.Infof("[kafka-debug] TLS configured: min_version=TLS1.2, ca_file_configured=true")
	} else {
		logx.Infof("[kafka-debug] TLS disabled")
	}
	return dialer, nil
}

// newTransport 供 kafka.Writer 使用的共享 Transport（SASL / TLS 与 Dialer 规则一致）。
func newTransport(username, password, caFile string) (*kafka.Transport, error) {
	transport := &kafka.Transport{
		DialTimeout: dialTimeout,
		IdleTimeout: 30 * time.Second,
	}
	mech, err := buildSASLMechanism(username, password)
	if err != nil {
		return nil, err
	}
	if mech != nil {
		transport.SASL = mech
	}
	tlsCfg, err := buildTLSConfig(caFile)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		transport.TLS = tlsCfg
	}
	return transport, nil
}

func logAuthMode(username, caFile string) {
	hasSASL := username != ""
	hasTLS := caFile != ""
	switch {
	case hasSASL && hasTLS:
		logx.Info("[xkafka] auth=SASL_SSL mechanism=SCRAM-SHA-512")
	case hasSASL:
		logx.Info("[xkafka] auth=SASL_PLAINTEXT mechanism=SCRAM-SHA-512")
	case hasTLS:
		logx.Info("[xkafka] auth=SSL (no SASL)")
	default:
		logx.Info("[xkafka] auth=PLAINTEXT (no SASL/TLS)")
	}
}
