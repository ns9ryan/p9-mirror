package checkin

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

const NameCheckIn = plugin.NameCheckIn

// Plugin 签到活动插件：消费签到/充值/投注三个 Topic，调用引擎走标准九段流水线
type Plugin struct {
	svc    *Service
	engine plugin.EventProcessor
}

// New 创建签到插件；engine 为引擎引用，opts 为 Service 配置
func New(engine plugin.EventProcessor, opts Options) *Plugin {
	return &Plugin{
		svc:    newService(opts),
		engine: engine,
	}
}

// Name 插件名称
func (p *Plugin) Name() string { return NameCheckIn }

// ActivityType 签到活动类型
func (p *Plugin) ActivityType() types.ActivityType { return types.ActivityTypeCheckIn }

// Service 返回 Service 供 Runtime 暴露 RPC 入口
func (p *Plugin) Service() *Service { return p.svc }

// Dispatch 解析 Kafka 消息并分发处理
func (p *Plugin) Dispatch(ctx context.Context, payload types.Payload) error {
	evt, err := buildEvent(payload)
	if err != nil || evt == nil {
		return err
	}
	if evt.OperatorCode == "" {
		logx.Errorf("[activity][plugin][checkin]plugin %s: operator code is empty topic=%s", p.Name(), payload.Name)
		return nil
	}
	ctx = ctxdata.WithOperatorCode(ctx, evt.OperatorCode)
	return p.handle(ctx, evt)
}

// handle 加载会员信息后将事件投递给引擎处理（走完整九段流水线）
func (p *Plugin) handle(ctx context.Context, evt *Event) error {
	processed, memberInfo, err := p.svc.Process(ctx, evt)
	if err != nil || processed == nil {
		return err
	}
	return p.engine.ProcessEvent(ctx, processed, types.ActivityTypeCheckIn, memberInfo, p.svc)
}
