package config

import (
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/service"

	"oa.98ent.com/p9/operator-game-order/pkg/database"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// Config 游戏订单 Consumer 服务配置
type Config struct {
	service.ServiceConf

	DatabaseConf database.DatabaseConf // 数据库配置
	KafkaConf    kafkaclient.Config    // Kafka 公共配置
	ConsumerConf ConsumerConf          // 订单事件消费配置
}

// ConsumerConf 订单事件消费配置
type ConsumerConf struct {
	// 消息拉取与分区队列
	MaxPollRecords int `json:",default=500"`  // 单次 Poll 最大消息数量
	QueueCapacity  int `json:",default=2500"` // 每个分区的队列容量
	PausePercent   int `json:",default=80"`   // 暂停拉取水位百分比
	ResumePercent  int `json:",default=40"`   // 恢复拉取水位百分比

	// 批量持久化
	BatchSize                 int           `json:",default=500"`  // 每批最大消息数量
	BatchWait                 time.Duration `json:",default=50ms"` // 最大组批等待时间
	MaxConcurrentTransactions int           `json:",default=8"`    // 共享数据库事务并发上限
}

// IsDebug 判断是否为开发或测试模式
func (c Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}

// Validate 校验订单事件消费配置
func (c Config) Validate() error {
	conf := c.ConsumerConf

	// 消息拉取与分区队列
	if conf.MaxPollRecords <= 0 {
		return fmt.Errorf("ConsumerConf.MaxPollRecords must be positive, got %d", conf.MaxPollRecords)
	}

	if conf.QueueCapacity <= 0 {
		return fmt.Errorf("ConsumerConf.QueueCapacity must be positive, got %d", conf.QueueCapacity)
	}

	// 暂停水位必须保留本轮 Poll 消息的接收空间
	if conf.PausePercent <= 0 || conf.PausePercent >= 100 {
		return fmt.Errorf("ConsumerConf.PausePercent must be between 1 and 99, got %d", conf.PausePercent)
	}

	// 恢复水位必须低于暂停水位
	if conf.ResumePercent < 0 || conf.ResumePercent >= conf.PausePercent {
		return fmt.Errorf(
			"ConsumerConf.ResumePercent must be between 0 and %d, got %d",
			conf.PausePercent-1,
			conf.ResumePercent,
		)
	}

	pauseAt, resumeAt := conf.QueueWatermarks()

	// 百分比换算为消息数量后仍需保持两个水位可区分
	if resumeAt >= pauseAt {
		return fmt.Errorf("ConsumerConf.QueueCapacity produces invalid watermarks: pause=%d, resume=%d", pauseAt, resumeAt)
	}

	// 单次 Poll 返回的消息可能全部属于同一个分区
	if conf.QueueCapacity-pauseAt < conf.MaxPollRecords {
		return fmt.Errorf(
			"ConsumerConf.QueueCapacity has insufficient reserved space: capacity=%d, pause=%d, MaxPollRecords=%d",
			conf.QueueCapacity,
			pauseAt,
			conf.MaxPollRecords,
		)
	}

	// 批量持久化
	if conf.BatchSize <= 0 {
		return fmt.Errorf("ConsumerConf.BatchSize must be positive, got %d", conf.BatchSize)
	}

	if conf.BatchWait <= 0 {
		return fmt.Errorf("ConsumerConf.BatchWait must be positive, got %s", conf.BatchWait)
	}

	if conf.MaxConcurrentTransactions <= 0 {
		return fmt.Errorf("ConsumerConf.MaxConcurrentTransactions must be positive, got %d", conf.MaxConcurrentTransactions)
	}

	return nil
}

// QueueWatermarks 返回分区队列暂停和恢复拉取的消息数量
func (c ConsumerConf) QueueWatermarks() (pauseAt, resumeAt int) {
	// 分开计算整数和余数部分, 避免容量直接乘以百分比时溢出
	count := func(percent int) int {
		return c.QueueCapacity/100*percent + c.QueueCapacity%100*percent/100
	}

	return count(c.PausePercent), count(c.ResumePercent)
}
