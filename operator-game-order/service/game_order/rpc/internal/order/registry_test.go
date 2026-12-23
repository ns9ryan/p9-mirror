package order

import (
	"context"
	"errors"
	"sync"
	"testing"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
)

// ==================== 测试准备 ====================

// unexpectedProducer 用于检查 Actor 创建和只读请求是否误发事件
type unexpectedProducer struct {
	t *testing.T // 当前测试
}

// ProduceSync 标记意外发送并阻止真实投递
func (p unexpectedProducer) ProduceSync(_ context.Context, _ ...*kgo.Record) kgo.ProduceResults {
	err := errors.New("unexpected order event publish")
	p.t.Error(err)
	return kgo.ProduceResults{{Err: err}}
}

// newTestRegistry 创建独立的测试节点和共享发布器
func newTestRegistry(t *testing.T) *Registry {
	t.Helper()

	node, err := StartNode()
	if err != nil {
		t.Fatalf("start actor node: %v", err)
	}

	t.Cleanup(func() {
		node.Stop()
		node.Wait()
	})

	publisher := kafka.NewPublisher(unexpectedProducer{t: t})
	registry := NewRegistry(node, publisher)
	if registry.publisher != publisher {
		t.Fatal("registry did not retain the supplied publisher")
	}

	return registry
}

// ==================== Actor 创建与隔离 ====================

// TestRegistrySharedPublisher 验证不同订单共享发布器且状态相互独立
func TestRegistrySharedPublisher(t *testing.T) {
	registry := newTestRegistry(t)

	firstKey := Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_001", // P9内部订单号
	}
	secondKey := Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_002", // P9内部订单号
	}

	first := registry.newActor(firstKey)
	second := registry.newActor(secondKey)

	// 所有 Actor 必须使用 Registry 持有的同一个发布器
	if first.publisher != registry.publisher || second.publisher != registry.publisher {
		t.Fatal("order actors must share the registry publisher")
	}

	// 仅修改尚未启动的测试实例
	first.state.Version = 1
	if first.state.Key != firstKey || second.state.Key != secondKey || second.state.Version != 0 {
		t.Fatal("order actors must have independent state")
	}
}

// TestRegistryGetOrCreate 验证订单Actor查找及并发创建
func TestRegistryGetOrCreate(t *testing.T) {
	registry := newTestRegistry(t)

	key := Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_001", // P9内部订单号
	}

	// 并发查找和创建同一个订单Actor
	const concurrency = 32

	pids := make([]gen.PID, concurrency)
	errs := make([]error, concurrency)

	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := range concurrency {
		wg.Go(func() {
			<-start
			pids[i], errs[i] = registry.GetOrCreate(key)
		})
	}

	close(start)
	wg.Wait()

	// 同一订单必须获得相同的PID
	for i := range concurrency {
		if errs[i] != nil {
			t.Fatalf("get or create actor: %v", errs[i])
		}

		if pids[i] != pids[0] {
			t.Fatalf("unexpected actor pid: %v", pids[i])
		}
	}

	// 不同订单必须使用独立的Actor
	otherPID, err := registry.GetOrCreate(Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_002", // P9内部订单号
	})
	if err != nil {
		t.Fatalf("create another order actor: %v", err)
	}

	if otherPID == pids[0] {
		t.Fatal("different orders share the same actor")
	}

	// 不同厅的相同订单号必须相互隔离
	otherOperatorPID, err := registry.GetOrCreate(Key{
		OperatorCode: "OP_002",    // 所属厅业务编码
		OrderNo:      "ORDER_001", // P9内部订单号
	})
	if err != nil {
		t.Fatalf("create another operator actor: %v", err)
	}

	if otherOperatorPID == pids[0] {
		t.Fatal("different operators share the same actor")
	}

	// 验证Actor内部订单标识
	info, err := registry.node.Inspect(pids[0])
	if err != nil {
		t.Fatalf("inspect actor: %v", err)
	}

	if info["operator_code"] != key.OperatorCode || info["order_no"] != key.OrderNo {
		t.Fatalf("unexpected actor state: %v", info)
	}
}

// ==================== Actor 同步调用 ====================

// TestRegistryCall 验证订单Actor同步调用及错误处理
func TestRegistryCall(t *testing.T) {
	registry := newTestRegistry(t)

	key := Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_001", // P9内部订单号
	}

	// 验证同步请求及自动创建Actor
	response, err := registry.Call(key, stateInfoRequest{})
	if err != nil {
		t.Fatalf("call order actor: %v", err)
	}

	info, ok := response.(stateInfoResponse)
	if !ok {
		t.Fatalf("unexpected response type: %T", response)
	}

	if info.Key != key || info.StateLoaded || info.Version != 0 {
		t.Fatalf("unexpected actor state: %+v", info)
	}

	pid, err := registry.GetOrCreate(key)
	if err != nil {
		t.Fatalf("get order actor: %v", err)
	}

	// 验证不支持的消息
	_, err = registry.Call(key, struct{}{})
	if !errors.Is(err, gen.ErrUnsupported) {
		t.Fatalf("unexpected error: %v", err)
	}

	// 验证订单标识不匹配的消息
	_, err = registry.node.Call(pid, callMessage{
		Key: Key{
			OperatorCode: "OP_002",    // 所属厅业务编码
			OrderNo:      "ORDER_001", // P9内部订单号
		},
		Payload: stateInfoRequest{}, // 查询运行时状态信息
	})
	if !errors.Is(err, gen.ErrIncorrect) {
		t.Fatalf("unexpected order key error: %v", err)
	}

	// 验证请求失败后Actor仍可正常处理消息
	if _, err := registry.Call(key, stateInfoRequest{}); err != nil {
		t.Fatalf("call actor after invalid request: %v", err)
	}

	currentPID, err := registry.GetOrCreate(key)
	if err != nil {
		t.Fatalf("get order actor after invalid request: %v", err)
	}

	if currentPID != pid {
		t.Fatal("order actor was replaced after invalid request")
	}
}

// serialProbeActor 用于验证Actor串行处理请求
type serialProbeActor struct {
	act.Actor

	count int // 已处理请求数量
}

// HandleCall 返回当前请求在 Actor 内的处理序号
func (a *serialProbeActor) HandleCall(_ gen.PID, _ gen.Ref, _ any) (any, error) {
	a.count++
	return a.count, nil
}

// TestRegistryCallSerial 验证同一订单的并发请求串行处理
func TestRegistryCallSerial(t *testing.T) {
	registry := newTestRegistry(t)

	key := Key{
		OperatorCode: "OP_001",    // 所属厅业务编码
		OrderNo:      "ORDER_001", // P9内部订单号
	}

	// 注册用于测试串行处理的Actor
	_, err := registry.node.SpawnRegister(
		key.actorName(),
		func() gen.ProcessBehavior {
			return &serialProbeActor{}
		},
		gen.ProcessOptions{},
	)
	if err != nil {
		t.Fatalf("spawn serial probe actor: %v", err)
	}

	// 并发调用同一个订单Actor
	const concurrency = 32

	responses := make([]any, concurrency)
	errs := make([]error, concurrency)

	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := range concurrency {
		wg.Go(func() {
			<-start
			responses[i], errs[i] = registry.Call(key, struct{}{})
		})
	}

	close(start)
	wg.Wait()

	// 记录各处理序号是否已返回, 下标0不使用
	receivedCounts := make([]bool, concurrency+1)

	// 验证处理序号在有效范围内且不重复
	for i := range concurrency {
		if errs[i] != nil {
			t.Fatalf("call order actor: %v", errs[i])
		}

		count, ok := responses[i].(int)
		if !ok || count < 1 || count > concurrency {
			t.Fatalf("unexpected response: %v", responses[i])
		}

		if receivedCounts[count] {
			t.Fatalf("duplicate response count: %d", count)
		}

		receivedCounts[count] = true
	}
}
