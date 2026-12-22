package consumer

import (
	"context"
	"strings"

	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/perr"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"

	"github.com/zeromicro/go-queue/kq"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/queue"
	"oa.98ent.com/p9/common/xkafka"
)

// PluginDispatcher 调度器能力：列出已注册插件并按名投递。
type PluginDispatcher interface {
	Plugins() []plugin.Plugin
	Dispatch(ctx context.Context, pluginName string, payload types.Payload) error
}

// StartKq 按 PluginKq 为已注册插件启动独立 Group 消费者。
func StartKq(sched PluginDispatcher, ctx *svc.ServiceContext) []queue.MessageQueue {
	if sched == nil {
		logx.Error("[activity][kq] scheduler is nil")
		return nil
	}
	if len(ctx.Config.KafkaConfig.Brokers) == 0 {
		logx.Error("[activity][kq] kafka brokers is empty")
		return nil
	}

	// 获取Kafka消费配置
	pluginKqConf := GetPluginKqConf(ctx.Config.KafkaConfig.ACLPrefix + strings.Replace(ctx.Config.Name, "rpc", "engine", 1))

	var queues []queue.MessageQueue
	for _, p := range sched.Plugins() {
		pluginName := p.Name()
		confs := pluginKqConf[pluginName]
		if len(confs) == 0 {
			logx.Infof("[activity][kq] plugin has no kafka config, skip plugin=%s", pluginName)
			continue
		}
		for _, conf := range confs {
			// 补充Kafka配置 brokers、username、password、caFile
			AdditionalKqConfig(&conf, ctx)
			topicName := conf.Topic
			logx.Debugf("[activity][kq] 启动消费者 plugin=%s topic=%s group=%s", pluginName, conf.Topic, conf.Group)
			q := xkafka.Consume(conf, func(ctx context.Context, msg xkafka.Message) error {
				logx.Debugf("[activity][kq] consume message plugin=%s topic=%s partition=%d offset=%d key=%s value=%s",
					pluginName, topicName, msg.Partition, msg.Offset, msg.Key, msg.Value)
				// 解码 payload统一封装到 xkafka.Payload 中
				payload, err := xkafka.DecodePayload([]byte(msg.Value))
				if err != nil {
					logx.Errorf("[activity][kq] decode payload error plugin=%s topic=%s partition=%d offset=%d err=%v",
						pluginName, topicName, msg.Partition, msg.Offset, err)
					return err
				}
				// 将xkafka.Payload 转换为 types.Payload
				payloadNew := types.Payload{
					ID:        payload.ID,
					Name:      payload.Name,
					Data:      payload.Data,
					Timestamp: payload.Timestamp,
					V:         payload.V,
					Ext:       payload.Ext,
				}
				// 分发消息给插件处理
				err = sched.Dispatch(ctx, pluginName, payloadNew)
				if err != nil {
					// 如果是永久错误，则跳过消息
					if perr.IsPermanent(err) {
						logx.Errorf("[activity][kq] permanent error, skip message plugin=%s topic=%s partition=%d offset=%d err=%v",
							pluginName, topicName, msg.Partition, msg.Offset, err)
						return nil
					}
					logx.Errorf("[activity][kq] retryable error plugin=%s topic=%s partition=%d offset=%d err=%v",
						pluginName, topicName, msg.Partition, msg.Offset, err)
					return err
				}
				return nil
			})
			if q != nil {
				queues = append(queues, q)
			}
		}
	}

	// 启动活动订单奖励派发消费携程
	queues = append(queues, PayoutRun(ctx))

	return queues
}

// StopKq 优雅停止所有消费者。
func StopKq(queues []queue.MessageQueue) {
	xkafka.StopMany(queues)
}

// AdditionalKqConfig 补充Kafka配置
func AdditionalKqConfig(conf *kq.KqConf, ctx *svc.ServiceContext) {
	if len(conf.Brokers) == 0 {
		conf.Brokers = ctx.Config.KafkaConfig.Brokers
	}
	if conf.Username == "" {
		conf.Username = ctx.Config.KafkaConfig.Username
	}
	if conf.Password == "" {
		conf.Password = ctx.Config.KafkaConfig.Password
	}
	if conf.CaFile == "" {
		conf.CaFile = ctx.Config.KafkaConfig.CaFile
	}
}
