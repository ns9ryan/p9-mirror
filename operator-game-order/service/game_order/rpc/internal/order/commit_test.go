package order

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// ==================== 测试准备 ====================

// commitProducer 模拟同步发布过程
type commitProducer struct {
	calls     int    // 实际发送次数
	err       error  // 模拟发送错误
	beforeAck func() // 返回确认前执行
}

// ProduceSync 模拟一次 Kafka 写入
func (p *commitProducer) ProduceSync(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
	p.calls++
	r := records[0]
	r.Topic = "orders"
	r.Partition = 1
	r.Offset = int64(p.calls)

	if p.beforeAck != nil {
		p.beforeAck()
	}

	return kgo.ProduceResults{{Record: r, Err: p.err}}
}

// newCommitActor 构造已确认订单不存在的测试实例
func newCommitActor(publisher *kafka.Publisher, orderNo string) *Actor {
	r := &Registry{publisher: publisher}
	a := r.newActor(Key{
		OperatorCode: "OP_001", // 所属厅业务编码
		OrderNo:      orderNo,  // P9 内部订单号
	})
	a.stateLoaded = true
	return a
}

// createEvent 构造零投注创建事件
func createEvent(key Key) event.OrderEvent {
	amount := int64(0)
	round := "ROUND-001"

	return event.OrderEvent{
		SchemaVersion: event.CurrentSchemaVersion, // 事件协议版本
		OperatorCode:  key.OperatorCode,           // 所属厅业务编码
		OrderNo:       key.OrderNo,                // P9 内部订单号
		OccurredAt:    1700000000000,              // 事件产生时间
		RequestID:     uuid.New(),                 // 本次 RPC 请求 ID

		// 创建投注
		OperationType: operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER,
		CreateData: &event.OrderCreateData{
			MemberGlobalID: uuid.New(),    // 会员全局唯一标识
			ProviderCode:   "P01",         // 游戏厂商编码
			CategoryCode:   "C01",         // 游戏分类编码
			GameCode:       "G01",         // 游戏编码
			GameRoundNo:    &round,        // 游戏局号
			BetAmount:      &amount,       // 投注金额
			BetAt:          1700000000000, // 投注时间
		},
		Change: &event.OrderChange{
			Version: 1,                                                   // 初始版本
			Status:  orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT, // 待结算
		},
	}
}

// ==================== 提交结果 ====================

// TestCommitEventConfirmed 验证确认前保留原状态及确认后推进版本
func TestCommitEventConfirmed(t *testing.T) {
	p := &commitProducer{}
	a := newCommitActor(kafka.NewPublisher(p), "ORDER_001")
	e := createEvent(a.state.Key)

	// 模拟发送后上下文已取消, Kafka 仍返回成功确认
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	p.beforeAck = func() {
		if a.state.Version != 0 || a.state.MemberGlobalID != uuid.Nil {
			t.Error("state changed before acknowledgement")
		}
		cancel()
	}

	if err := a.commitEvent(ctx, e); err != nil {
		t.Fatal(err)
	}

	if ctx.Err() == nil || p.calls != 1 || a.pending != nil || a.state.Version != 1 ||
		a.state.MemberGlobalID != e.CreateData.MemberGlobalID {
		t.Fatalf("unexpected creation result: %+v", a.state)
	}

	// 修改原事件不能影响已提交状态
	*e.CreateData.GameRoundNo = "CHANGED"
	if a.state.GameRoundNo == nil || *a.state.GameRoundNo != "ROUND-001" {
		t.Fatal("state shares round number with event")
	}
}

// TestCommitEventTransitions 验证五种操作和结算数据清空
func TestCommitEventTransitions(t *testing.T) {
	p := &commitProducer{}
	a := newCommitActor(kafka.NewPublisher(p), "ORDER_001")
	e := createEvent(a.state.Key)

	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	// 零输赢结算
	loss, at := int64(0), int64(1700000001000)
	e.OperationIndex = 1
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER
	e.CreateData = nil
	e.Change = &event.OrderChange{
		Version:       2,                                        // 订单版本
		Status:        orderpb.OrderStatus_ORDER_STATUS_SETTLED, // 已结算
		MemberWinLoss: &loss,                                    // 会员净输赢
		SettledAt:     &at,                                      // 结算时间
	}

	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	loss = 100
	if a.state.MemberWinLoss == nil || *a.state.MemberWinLoss != 0 ||
		a.state.SettledAt == nil || a.state.SettledAt.UnixMilli() != at {
		t.Fatal("invalid settlement state")
	}

	// 已结算订单不能直接取消
	e.OperationIndex = 2
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET
	e.Change = &event.OrderChange{
		Version: 3,                                         // 订单版本
		Status:  orderpb.OrderStatus_ORDER_STATUS_CANCELED, // 已取消
	}

	if err := a.commitEvent(t.Context(), e); err == nil || p.calls != 2 || a.state.Version != 2 {
		t.Fatal("direct cancellation of settled order was not blocked")
	}

	// 新请求先回滚结算并清空结算数据
	e.RequestID = uuid.New()
	e.OperationIndex = 0
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT
	e.Change.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT

	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	if a.state.MemberWinLoss != nil || a.state.SettledAt != nil || a.state.Version != 3 {
		t.Fatal("rollback did not clear settlement data")
	}

	// 取消投注
	e.OperationIndex = 1
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET
	e.Change.Version = 4
	e.Change.Status = orderpb.OrderStatus_ORDER_STATUS_CANCELED

	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	// 恢复投注
	e.OperationIndex = 2
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_RESTORE_BET
	e.Change.Version = 5
	e.Change.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT

	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	if p.calls != 5 || a.state.Version != 5 || a.state.Status != e.Change.Status {
		t.Fatal("unexpected restored order")
	}
}

// TestCommitEventBeforeSend 验证发送前失败不会推进状态或冻结订单
func TestCommitEventBeforeSend(t *testing.T) {
	p := &commitProducer{}
	a := newCommitActor(kafka.NewPublisher(p), "ORDER_001")
	e := createEvent(a.state.Key)
	original := a.state

	// 未加载不代表已确认不存在
	a.stateLoaded = false
	if err := a.commitEvent(t.Context(), e); !errors.Is(err, errStateNotLoaded) {
		t.Fatalf("unexpected unloaded state error: %v", err)
	}
	a.stateLoaded = true

	// 其他厅的同订单号
	other := e
	other.OperatorCode = "OP_002"
	if err := a.commitEvent(t.Context(), other); err == nil {
		t.Fatal("accepted another operator's event")
	}

	// 跳过版本
	e.Change.Version = 2
	if err := a.commitEvent(t.Context(), e); err == nil {
		t.Fatal("accepted nonconsecutive version")
	}
	e.Change.Version = 1

	// 事件协议校验失败
	invalid := e
	invalid.RequestID = uuid.Nil
	if err := a.commitEvent(t.Context(), invalid); err == nil {
		t.Fatal("accepted invalid event")
	}

	// 发布上下文在发送前已取消
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := a.commitEvent(ctx, e); !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation error: %v", err)
	}

	if p.calls != 0 || a.state != original || a.pending != nil {
		t.Fatal("pre-send failure affected order")
	}

	// 后续合法操作仍能提交
	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

// TestCommitEventUnknown 验证未决订单暂停写入且不影响其他订单
func TestCommitEventUnknown(t *testing.T) {
	p := &commitProducer{}
	publisher := kafka.NewPublisher(p)
	a := newCommitActor(publisher, "ORDER_001")
	e := createEvent(a.state.Key)

	// 第一项已确认
	if err := a.commitEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	original := a.state

	// 第二项取消投注时发送超时
	p.err = context.DeadlineExceeded
	e.OperationIndex = 1
	e.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET
	e.CreateData = nil
	e.Change = &event.OrderChange{
		Version: 2,                                         // 目标版本
		Status:  orderpb.OrderStatus_ORDER_STATUS_CANCELED, // 已取消
	}

	err := a.commitEvent(t.Context(), e)
	if !errors.Is(err, kafka.ErrPublishUnknown) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected publish error: %v", err)
	}

	if a.state != original || a.pending == nil || a.pending.RequestID != e.RequestID ||
		a.pending.Version != 2 || a.pending.OperationIndex != 1 {
		t.Fatal("lost confirmed state or unresolved operation")
	}

	// 诊断结果保留最后确认的版本并标明未决
	response, err := a.handleRequest(callMessage{
		Key:     a.state.Key,        // 订单唯一标识
		Payload: stateInfoRequest{}, // 运行时状态查询
	})
	if err != nil {
		t.Fatal(err)
	}

	info, ok := response.(stateInfoResponse)
	if !ok || !info.CommitPending || info.Version != 1 {
		t.Fatalf("unexpected state info: %+v", info)
	}

	// Producer 恢复后仍禁止同订单再次提交
	p.err = nil
	e.RequestID = uuid.New()
	e.OperationIndex = 0

	if err := a.commitEvent(t.Context(), e); !errors.Is(err, errCommitPending) || p.calls != 2 {
		t.Fatalf("unresolved order was not isolated: %v", err)
	}

	// 同一 Publisher 下的其他订单可继续提交
	other := newCommitActor(publisher, "ORDER_002")
	if err := other.commitEvent(t.Context(), createEvent(other.state.Key)); err != nil {
		t.Fatal(err)
	}

	if other.state.Version != 1 || p.calls != 3 || a.state != original || a.pending == nil {
		t.Fatal("unexpected cross-order effect")
	}
}
