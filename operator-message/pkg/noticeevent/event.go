// Package noticeevent 传递入库后的实时提醒，PG仍是通知和阅读记录的唯一来源。
package noticeevent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
)

// Config 可选Redis连接，缺配置不影响原API/RPC启动。
type Config struct {
	Enabled bool   `json:",optional"` // 默认关闭；开启后须配置Host。
	Host    string `json:",optional"` // 分站Redis地址，API和RPC须相同。
	Pass    string `json:",optional"` // Redis认证密码，无密码时为空。
	DB      int    `json:",optional"` // Redis逻辑库；Pub/Sub隔离仍依靠Channel。
	Channel string `json:",optional"` // 每套环境使用独立频道，API与RPC须一致。
}

// Event 仅提醒前端重新查询，不包含通知正文或登录凭据。
type Event struct {
	Type         string       `json:"type"`                  // notice_created或sync_required。
	OperatorCode string       `json:"operator_code"`         // 已保存通知所属分站。
	NoticeID     int64        `json:"notice_id"`             // 本地通知ID，重新同步时为0。
	Maintenance  *Maintenance `json:"maintenance,omitempty"` // 后台维护公开元数据，与会员通知完全分开。
}

// Maintenance 仅给本站管理员展示维护或退出，不能携带认证凭据或会员身份。
type Maintenance struct {
	EventID  int64 `json:"event_id"`  // operator-base保存的事件ID。
	Revision int64 `json:"revision"`  // 当前维护版本。
	StartsAt int64 `json:"starts_at"` // Unix毫秒，计划开始。
	EndsAt   int64 `json:"ends_at"`   // Unix毫秒，预计结束；维护须手动开放。
}

// IsMaintenance 限定公开状态提醒，不能把任意Redis事件当作免认证的业务消息。
func (event Event) IsMaintenance() bool {
	if event.Maintenance == nil || event.OperatorCode == "" || event.Maintenance.EventID <= 0 ||
		event.Maintenance.Revision <= 0 {
		return false
	}
	switch event.Type {
	case "maintenance_warning", "maintenance_started", "maintenance_ended", "force_logout":
		return true
	default:
		return false
	}
}

// NewClient 不进行Ping或等待连接，Redis故障由发布和订阅处处理。
func NewClient(c Config) *redis.Client {
	if !c.Enabled {
		return nil
	}
	if c.Host == "" || c.Channel == "" {
		logx.Error("通知Redis缺少Host或Channel，实时提醒未启用")
		return nil
	}
	return redis.NewClient(&redis.Options{
		Addr:                  c.Host,          // 显式分站Redis地址。
		Password:              c.Pass,          // 仅传递给客户端。
		DB:                    c.DB,            // 不操作业务数据库。
		DialTimeout:           time.Second,     // 限制连接等待。
		ReadTimeout:           2 * time.Second, // 限制单次读取。
		WriteTimeout:          2 * time.Second, // 限制单次发布。
		MaxRetries:            -1,              // 单次失败交给业务补查，不拖延保存回执。
		ContextTimeoutEnabled: true,            // 发布的1秒截止时间同时限制底层网络读写。
	})
}

// Publish 保存成功后尽力发布；失败仅记日志，前端重连或恢复订阅后必须补查PG。
func Publish(ctx context.Context, client *redis.Client, channel string, event Event) {
	if client == nil {
		return
	}
	data, err := json.Marshal(event) // 仅编码提醒元数据，不把正文或登录凭据发到Redis频道。
	if err != nil {
		return
	}
	publishCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	// 实际发布最多等待1秒，失败只记日志；已成功保存的PG通知不能因此回滚。
	if err = client.Publish(publishCtx, channel, data).Err(); err != nil {
		logx.WithContext(ctx).Errorw("通知已保存但实时提醒发布失败，须补查通知列表",
			logx.Field("operator_code", event.OperatorCode),
			logx.Field("notice_id", event.NoticeID),
			logx.Field("error", err))
	}
}

// Subscribe 使用每个API实例各自的订阅；重连收到订阅确认后广播补查提醒，期间不轮询PG。
func Subscribe(ctx context.Context, client *redis.Client, channel string, handle func(Event)) {
	if client == nil {
		return
	}
	for ctx.Err() == nil {
		err := readEvents(ctx, client, channel, handle) // 阻塞接收Redis消息，连接中断才返回并进入等待重试。
		if ctx.Err() != nil {
			return
		}
		logx.WithContext(ctx).Errorw("通知Redis订阅中断，5秒后重试；通知仍保存在PG",
			logx.Field("error", err))
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

// readEvents 关闭订阅解除阻塞，返回接收错误供调用方记录；重订阅后提醒补查离线窗口。
func readEvents(ctx context.Context, client *redis.Client, channel string, handle func(Event)) error {
	pubsub := client.Subscribe(ctx, channel) // 当前API实例独立订阅，事件不会被其他API实例消费掉。
	defer pubsub.Close()
	stop := context.AfterFunc(ctx, func() { _ = pubsub.Close() }) // 退出时关闭订阅，解除Receive的阻塞。
	defer stop()
	for ctx.Err() == nil {
		value, err := pubsub.Receive(ctx)
		if err != nil {
			return err
		}
		switch value := value.(type) {
		case *redis.Subscription:
			// 首次订阅和恢复订阅都要求浏览器补查PG，补上Redis离线期间可能遗漏的提醒。
			handle(Event{
				Type: "sync_required", // 订阅确认后提醒补查，通知ID为0、分站为空表示全量同步。
			})
		case *redis.Message:
			var event Event
			if json.Unmarshal([]byte(value.Payload), &event) == nil &&
				((event.Type == "notice_created" && event.OperatorCode != "" && event.NoticeID > 0) || event.IsMaintenance()) {
				handle(event) // 交给API内存连接管理器按分站过滤，不直接向其他分站广播。
			}
		}
	}
	return ctx.Err()
}
