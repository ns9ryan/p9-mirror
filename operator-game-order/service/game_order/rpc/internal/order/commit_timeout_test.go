package order

import (
	"errors"
	"sync"
	"testing"

	"ergo.services/ergo/gen"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
)

// lateAckRequest 仅用于触发测试订单的创建
type lateAckRequest struct{}

// lateAckActor 在真实 Ergo 节点中验证超时后的提交
type lateAckActor struct {
	*Actor
	t *testing.T // 当前测试
}

// HandleCall 处理测试请求, 其余消息沿用订单 Actor 的处理流程
func (a *lateAckActor) HandleCall(from gen.PID, ref gen.Ref, request any) (any, error) {
	if _, ok := request.(lateAckRequest); !ok {
		return a.Actor.HandleCall(from, ref, request)
	}

	// 用测试生命周期模拟独立于调用方的发布上下文
	err := a.commitEvent(a.t.Context(), createEvent(a.state.Key))
	if err != nil {
		a.t.Errorf("commit after call timeout: %v", err)
	}

	return err == nil, nil
}

// TestCommitEventAfterCallTimeout 验证调用方超时后 Actor 仍按 Kafka 确认更新状态
func TestCommitEventAfterCallTimeout(t *testing.T) {
	node, err := StartNode()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		node.Stop()
		node.Wait()
	})

	// 通过通道控制确认时间, 测试提前结束时也要解除阻塞
	sent := make(chan struct{})
	ack := make(chan struct{})
	confirm := sync.OnceFunc(func() { close(ack) })
	defer confirm()

	p := &commitProducer{}
	p.beforeAck = func() {
		if p.calls == 1 {
			close(sent)
		}
		<-ack
	}

	registry := NewRegistry(node, kafka.NewPublisher(p))

	key := Key{
		OperatorCode: "OP_001", // 所属厅业务编码
		OrderNo:      "LATE_1", // P9 内部订单号
	}

	// 仅测试实例模拟已确认订单不存在
	pid, err := node.SpawnRegister(
		key.actorName(),
		func() gen.ProcessBehavior {
			a := registry.newActor(key)
			a.stateLoaded = true
			return &lateAckActor{Actor: a, t: t}
		},
		gen.ProcessOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}

	// 调用方只等待 1 秒, 此时 Producer 尚未返回确认
	_, err = node.CallWithTimeout(pid, lateAckRequest{}, 1)
	if !errors.Is(err, gen.ErrTimeout) {
		t.Fatalf("expected Ergo call timeout, got %v", err)
	}

	// 确认调用方超时前已经开始发布事件
	select {
	case <-sent:
	default:
		t.Fatal("call timed out before publishing started")
	}

	// 调用方已超时, 现在允许 Producer 返回成功
	confirm()

	// 通过同一 Actor 的消息队列读取结果
	response, err := registry.Call(key, stateInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}

	info, ok := response.(stateInfoResponse)
	if !ok || info.Key != key || !info.StateLoaded || info.Version != 1 || info.CommitPending {
		t.Fatalf("unexpected state after late ack: %+v", response)
	}

	// 验证原 Actor 仍然存活且事件仅发送一次
	current, err := node.ProcessPID(key.actorName())
	if err != nil || current != pid || p.calls != 1 {
		t.Fatalf("actor changed or event resent: pid=%v calls=%d err=%v", current, p.calls, err)
	}
}
