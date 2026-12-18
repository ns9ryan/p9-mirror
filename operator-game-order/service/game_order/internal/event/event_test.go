package event

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// TestCreateOrderEvent 测试创建订单事件的编解码及数据一致性
func TestCreateOrderEvent(t *testing.T) {
	event := newTestCreateOrderEvent()

	// 编码事件
	data, err := Encode(event)
	if err != nil {
		t.Fatal(err)
	}

	// 解码事件
	decoded, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	// 验证编解码前后的数据一致性
	if !reflect.DeepEqual(event, decoded) {
		t.Fatalf("decoded event mismatch: %+v", decoded)
	}
}

// TestOrderChangeEvent 测试订单结算及结算回滚事件
func TestOrderChangeEvent(t *testing.T) {
	event := newTestCreateOrderEvent()
	previousOperationID := event.Operation.OrderOperationID
	settlementOperationID := uuid.New()
	memberWinLoss := int64(0)
	settledAt := event.OccurredAt + 1000

	// ==================== 订单结算 ====================

	// 构造结算操作回执
	event.Operation.OrderOperationID = settlementOperationID
	event.Operation.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER // 订单结算
	event.Operation.PreviousOperationID = &previousOperationID

	// 构造结算后的订单状态
	event.Change = &OrderChange{
		Version:              2,                                        // 订单状态版本号
		Status:               orderpb.OrderStatus_ORDER_STATUS_SETTLED, // 已结算
		MemberWinLoss:        &memberWinLoss,                           // 会员净输赢
		SettledAt:            &settledAt,                               // 结算时间
		LastOrderOperationID: &settlementOperationID,                   // 当前有效操作ID
	}

	// 编解码结算事件
	data, err := Encode(event)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	// 验证编解码前后的数据一致性
	if !reflect.DeepEqual(event, decoded) {
		t.Fatalf("decoded event mismatch: %+v", decoded)
	}

	// 结算事件不应包含订单创建数据
	if bytes.Contains(data, []byte(`"create_data"`)) {
		t.Fatal("order update event must not contain create data")
	}

	// ==================== 结算回滚 ====================

	rollbackOperationID := uuid.New()

	// 构造结算回滚操作回执
	event.Operation.OrderOperationID = rollbackOperationID
	event.Operation.OperationType = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT // 结算回滚
	event.Operation.PreviousOperationID = &settlementOperationID
	event.Operation.TargetOperationID = &settlementOperationID

	// 构造结算回滚后的订单状态
	event.Change = &OrderChange{
		Version:              3,                                                   // 订单状态版本号
		Status:               orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT, // 待结算
		MemberWinLoss:        nil,                                                 // 清空会员净输赢
		SettledAt:            nil,                                                 // 清空结算时间
		LastOrderOperationID: &rollbackOperationID,                                // 当前有效操作ID
	}

	// 编码结算回滚事件
	data, err = Encode(event)
	if err != nil {
		t.Fatal(err)
	}

	// 回滚事件必须明确表达需要清空的结算字段
	if !bytes.Contains(data, []byte(`"member_win_loss":null`)) || !bytes.Contains(data, []byte(`"settled_at":null`)) {
		t.Fatal("rollback event must contain explicit null settlement fields")
	}

	// 解码结算回滚事件
	decoded, err = Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	// 验证编解码前后的数据一致性
	if !reflect.DeepEqual(event, decoded) {
		t.Fatalf("decoded event mismatch: %+v", decoded)
	}
}

// TestRejectedOrderEvent 测试永久业务拒绝事件仅记录操作回执
func TestRejectedOrderEvent(t *testing.T) {
	event := newTestCreateOrderEvent()

	// 模拟订单已存在导致创建操作被拒绝
	event.Operation.OperationStatus = operationpb.OrderOperationStatus_ORDER_OPERATION_STATUS_REJECTED   // 永久业务拒绝
	event.Operation.ErrorCode = operationpb.OperationErrorCode_OPERATION_ERROR_CODE_ORDER_ALREADY_EXISTS // 订单已存在
	event.Change = nil

	// 编解码拒绝事件
	data, err := Encode(event)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	// 验证编解码前后的数据一致性
	if !reflect.DeepEqual(event, decoded) {
		t.Fatalf("decoded event mismatch: %+v", decoded)
	}

	// 永久业务拒绝事件不应包含订单变更数据
	if bytes.Contains(data, []byte(`"change"`)) {
		t.Fatal("rejected event must not contain order change")
	}
}

// TestInvalidOrderEvent 测试无效订单事件的编解码拦截
func TestInvalidOrderEvent(t *testing.T) {
	tests := []struct {
		name   string            // 测试用例名称
		change func(*OrderEvent) // 构造无效事件
	}{
		{
			name: "unsupported schema version",
			change: func(e *OrderEvent) {
				e.SchemaVersion = 999
			},
		},
		{
			name: "missing order key",
			change: func(e *OrderEvent) {
				e.OrderNo = ""
			},
		},
		{
			name: "missing operation ID",
			change: func(e *OrderEvent) {
				e.Operation.OrderOperationID = uuid.Nil
			},
		},
		{
			name: "missing request hash",
			change: func(e *OrderEvent) {
				e.Operation.RequestHash = ""
			},
		},
		{
			name: "missing successful order change",
			change: func(e *OrderEvent) {
				e.Change = nil
			},
		},
		{
			name: "missing create data",
			change: func(e *OrderEvent) {
				e.Change.CreateData = nil
			},
		},
		{
			name: "invalid create version",
			change: func(e *OrderEvent) {
				e.Change.Version = 2
			},
		},
		{
			name: "rejected operation with order change",
			change: func(e *OrderEvent) {
				// 永久业务拒绝不允许包含订单变更
				e.Operation.OperationStatus = operationpb.OrderOperationStatus_ORDER_OPERATION_STATUS_REJECTED
				e.Operation.ErrorCode = operationpb.OperationErrorCode_OPERATION_ERROR_CODE_ORDER_ALREADY_EXISTS
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 构造无效订单事件
			event := newTestCreateOrderEvent()
			tt.change(&event)

			// 无效事件不能通过编码校验
			if _, err := Encode(event); err == nil {
				t.Fatal("expected encode error")
			}

			// 跳过编码校验, 直接生成无效事件数据
			data, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}

			// 无效事件不能通过解码校验
			if _, err := Decode(data); err == nil {
				t.Fatal("expected decode error")
			}
		})
	}
}

// newTestCreateOrderEvent 构造测试用的合法订单创建事件
func newTestCreateOrderEvent() OrderEvent {
	orderOperationID := uuid.New()
	gameBetOperationID := uuid.New()
	gameRoundNo := "ROUND-001"

	return OrderEvent{
		SchemaVersion: CurrentSchemaVersion, // 事件协议版本
		OperatorCode:  "OP_TEST",            // 所属厅业务编码
		OrderNo:       "ORDER-001",          // P9内部订单号
		OccurredAt:    1700000000000,        // 事件产生时间

		// 本次操作回执
		Operation: OperationReceipt{
			OrderOperationID: orderOperationID,                                                  // 本次订单操作唯一标识
			RequestHash:      "test-request-hash",                                               // 请求参数摘要
			OperationType:    operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER,  // 创建订单
			OperationStatus:  operationpb.OrderOperationStatus_ORDER_OPERATION_STATUS_SUCCEEDED, // 操作成功
		},

		// 订单变更结果
		Change: &OrderChange{
			Version:              1,                                                   // 初始状态版本号
			Status:               orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT, // 待结算
			LastOrderOperationID: &orderOperationID,                                   // 当前有效操作ID

			CreateData: &OrderCreateData{
				MemberGlobalID: uuid.New(), // 会员全局唯一标识

				// 游戏关联信息
				ProviderCode: "PROVIDER-001", // 游戏厂商编码
				CategoryCode: "CATEGORY-001", // 游戏分类编码
				GameCode:     "GAME-001",     // 游戏编码
				GameRoundNo:  &gameRoundNo,   // 游戏局号

				// 投注信息
				BetAmount:          100,                 // 投注金额
				GameBetOperationID: &gameBetOperationID, // GameBet钱包操作唯一标识
				BetAt:              1700000000000,       // 投注时间
			},
		},
	}
}
