package xkafka

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/zeromicro/go-queue/kq"
	"github.com/zeromicro/go-zero/core/logx"
)

// Producer 按 topic 懒创建 kafka.Writer 的 Kafka 生产者。
// brokers 为空时所有 Push* 直接成功返回（no-op），便于本地未配 Kafka 时不挡主流程。
// 同一 Producer 可向多个 topic 发；每个 topic 一个 Writer，共享 Transport，并发 Push 安全。
// 进程退出前应 Close，否则底层 Writer 的缓冲可能未刷出。
type Producer struct {
	brokers                []string
	username               string
	password               string
	caFile                 string
	allowAutoTopicCreation bool
	batchTimeout           time.Duration
	mu                     sync.Mutex
	transport              *kafka.Transport
	writers                map[string]*kafka.Writer
}

// NewProducerWithDef 用默认选项创建生产者。
// 默认：允许自动建 topic、BatchTimeout=10ms。
// 不使用 SyncPush：kafka-go 默认 BatchTimeout 约 1s，同步推会把每次发送卡住约一秒。
func NewProducerWithDef(brokers []string) *Producer {
	return NewProducerFromConfig(ProducerConfig{
		Brokers:                brokers,
		AllowAutoTopicCreation: true,
		BatchTimeout:           10 * time.Millisecond,
	})
}

// NewProducer 用自定义 kq.PushOption 创建生产者（兼容旧调用）。
// opts 为空时与 NewProducerWithDef 相同。
// 注意：kq.PushOption 无法再应用到底层 Writer；有认证需求请用 NewProducerFromConfig。
// 非空 opts 时仍按默认 BatchTimeout/AutoTopic 创建（与历史业务用法一致）。
func NewProducer(brokers []string, opts []kq.PushOption) *Producer {
	_ = opts
	return NewProducerWithDef(brokers)
}

// ProducerConfig 生产者完整配置（含 SASL / TLS）。
type ProducerConfig struct {
	Brokers                []string
	Username               string
	Password               string
	CaFile                 string
	AllowAutoTopicCreation bool
	BatchTimeout           time.Duration // <=0 时默认 10ms
}

// NewProducerFromConfig 按完整配置创建生产者，支持 SCRAM-SHA-512 与可选 TLS。
func NewProducerFromConfig(cfg ProducerConfig) *Producer {
	batchTimeout := cfg.BatchTimeout
	if batchTimeout <= 0 {
		batchTimeout = 10 * time.Millisecond
	}
	p := &Producer{
		brokers:                append([]string(nil), cfg.Brokers...),
		username:               cfg.Username,
		password:               cfg.Password,
		caFile:                 cfg.CaFile,
		allowAutoTopicCreation: cfg.AllowAutoTopicCreation,
		batchTimeout:           batchTimeout,
		writers:                make(map[string]*kafka.Writer),
	}
	if len(p.brokers) == 0 {
		return p
	}
	transport, err := newTransport(p.username, p.password, p.caFile)
	if err != nil {
		logx.Errorf("[xkafka] build producer transport failed err=%v", err)
		return p
	}
	p.transport = transport
	logAuthMode(p.username, p.caFile)
	return p
}

// writer 按 topic 返回已有 Writer，没有则创建并缓存。
// Producer 为 nil、brokers 为空、transport 未就绪或 topic 为空时返回 nil，调用方按 no-op 处理。
func (p *Producer) writer(topic string) *kafka.Writer {
	if p == nil || len(p.brokers) == 0 || p.transport == nil || topic == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if w, ok := p.writers[topic]; ok {
		return w
	}
	w := &kafka.Writer{
		Addr:                   kafka.TCP(p.brokers...),
		Topic:                  topic,
		Balancer:               &kafka.LeastBytes{},
		Compression:            kafka.Snappy,
		AllowAutoTopicCreation: p.allowAutoTopicCreation,
		BatchTimeout:           p.batchTimeout,
		Transport:              p.transport,
	}
	p.writers[topic] = w
	return w
}

// Push 向 topic 发送原始字符串，不带业务 Key（使用纳秒时间戳作 Key，与旧 kq.Pusher 行为一致）。
// 无可用 Writer 时返回 nil。ctx 可用于超时/取消。
func (p *Producer) Push(ctx context.Context, topic, payload string) error {
	return p.PushWithKey(ctx, topic, strconv.FormatInt(time.Now().UnixNano(), 10), payload)
}

// PushWithKey 向 topic 发送带 Key 的原始字符串。
// 相同 Key 会进同一分区，适合要保序的业务。无可用 Writer 时返回 nil。
func (p *Producer) PushWithKey(ctx context.Context, topic, key, payload string) error {
	w := p.writer(topic)
	if w == nil {
		return nil
	}
	return w.WriteMessages(ctx, kafka.Message{
		Key:   []byte(key),
		Value: []byte(payload),
	})
}

// PushPayload 将 Payload 序列化为 JSON 后发送，不带 Key。
// 信封字段见 Payload（name/data/time/v/ext）。Marshal 失败才返回 error。
func (p *Producer) PushPayload(ctx context.Context, topic string, payload Payload) error {
	return p.PushPayloadWithKey(ctx, topic, "", payload)
}

// PushPayloadWithKey 将 Payload 序列化为 JSON 后发送。
// key 为空等价于 PushPayload；非空则走 PushWithKey 以固定分区。
func (p *Producer) PushPayloadWithKey(ctx context.Context, topic, key string, payload Payload) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if key == "" {
		return p.Push(ctx, topic, string(raw))
	}
	return p.PushWithKey(ctx, topic, key, string(raw))
}

// Close 关闭并丢弃已创建的全部 Writer，刷新剩余缓冲。
// Producer 为 nil 时直接返回。关闭后同一实例再 Push 会为对应 topic 新建 Writer。
func (p *Producer) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for topic, w := range p.writers {
		if w != nil {
			_ = w.Close()
		}
		delete(p.writers, topic)
	}
}
