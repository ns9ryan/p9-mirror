package config

import (
	"strings"
	"testing"
	"time"
)

// TestConsumerConfInvalid 验证非法消费配置
func TestConsumerConfInvalid(t *testing.T) {
	// 构造合法的消费配置
	base := ConsumerConf{
		MaxPollRecords:            500,                   // 单次 Poll 最大消息数量
		QueueCapacity:             2500,                  // 每个分区的队列容量
		PausePercent:              80,                    // 暂停拉取水位百分比
		ResumePercent:             40,                    // 恢复拉取水位百分比
		BatchSize:                 500,                   // 每批最大消息数量
		BatchWait:                 50 * time.Millisecond, // 最大组批等待时间
		MaxConcurrentTransactions: 8,                     // 数据库事务并发上限
	}

	// 队列预留空间恰好能够容纳一次完整 Poll
	c := Config{ConsumerConf: base}
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}

	tests := []struct {
		name    string              // 测试场景
		modify  func(*ConsumerConf) // 修改消费配置
		wantErr string              // 预期错误信息
	}{
		// 消息拉取与分区队列
		{
			name:    "zero max poll records",
			modify:  func(c *ConsumerConf) { c.MaxPollRecords = 0 },
			wantErr: "MaxPollRecords",
		},
		{
			name:    "zero queue capacity",
			modify:  func(c *ConsumerConf) { c.QueueCapacity = 0 },
			wantErr: "QueueCapacity",
		},
		{
			name:    "zero pause percent",
			modify:  func(c *ConsumerConf) { c.PausePercent = 0 },
			wantErr: "PausePercent",
		},
		{
			name:    "pause percent reaches 100",
			modify:  func(c *ConsumerConf) { c.PausePercent = 100 },
			wantErr: "PausePercent",
		},
		{
			name:    "negative resume percent",
			modify:  func(c *ConsumerConf) { c.ResumePercent = -1 },
			wantErr: "ResumePercent",
		},
		{
			name:    "resume equals pause",
			modify:  func(c *ConsumerConf) { c.ResumePercent = 80 },
			wantErr: "ResumePercent",
		},
		{
			name:    "resume exceeds pause",
			modify:  func(c *ConsumerConf) { c.ResumePercent = 90 },
			wantErr: "ResumePercent",
		},
		{
			name: "equal calculated watermarks",
			modify: func(c *ConsumerConf) {
				// 百分比不同, 但换算后的消息数量均为 7
				c.QueueCapacity = 10
				c.MaxPollRecords = 1
				c.PausePercent = 79
				c.ResumePercent = 71
			},
			wantErr: "invalid watermarks",
		},
		{
			name:    "insufficient reserved space",
			modify:  func(c *ConsumerConf) { c.MaxPollRecords = 501 },
			wantErr: "insufficient reserved space",
		},

		// 批量持久化
		{
			name:    "zero batch size",
			modify:  func(c *ConsumerConf) { c.BatchSize = 0 },
			wantErr: "BatchSize",
		},
		{
			name:    "zero batch wait",
			modify:  func(c *ConsumerConf) { c.BatchWait = 0 },
			wantErr: "BatchWait",
		},
		{
			name:    "zero max concurrent transactions",
			modify:  func(c *ConsumerConf) { c.MaxConcurrentTransactions = 0 },
			wantErr: "MaxConcurrentTransactions",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 每个测试独立修改配置副本
			c := Config{ConsumerConf: base}
			tt.modify(&c.ConsumerConf)

			err := c.Validate()
			if err == nil {
				t.Fatal("expected consumer config validation error")
			}

			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestQueueWatermarks 验证分区队列暂停和恢复水位计算
func TestQueueWatermarks(t *testing.T) {
	tests := []struct {
		name          string // 测试场景
		queueCapacity int    // 分区队列容量
		pausePercent  int    // 暂停拉取水位百分比
		resumePercent int    // 恢复拉取水位百分比
		wantPause     int    // 预期暂停拉取消息数量
		wantResume    int    // 预期恢复拉取消息数量
	}{
		{"standard capacity", 2500, 80, 40, 2000, 1000},
		{"fractional watermarks", 103, 75, 25, 77, 25},
		{"small capacity", 9, 80, 40, 7, 3},
		{"resume when empty", 100, 80, 0, 80, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := ConsumerConf{
				QueueCapacity: tt.queueCapacity,
				PausePercent:  tt.pausePercent,
				ResumePercent: tt.resumePercent,
			}

			pauseAt, resumeAt := c.QueueWatermarks()

			if pauseAt != tt.wantPause || resumeAt != tt.wantResume {
				t.Fatalf(
					"unexpected queue watermarks: expected pause=%d resume=%d, got pause=%d resume=%d",
					tt.wantPause,
					tt.wantResume,
					pauseAt,
					resumeAt,
				)
			}
		})
	}
}
