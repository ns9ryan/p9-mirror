package event

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// 测试用操作类型, 直接引用 Proto 枚举
const (
	testCreate   = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER        // 创建投注
	testSettle   = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER        // 结算
	testRollback = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT // 结算回滚
	testCancel   = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET          // 取消投注
	testRestore  = operationpb.OrderOperationType_ORDER_OPERATION_TYPE_RESTORE_BET         // 恢复投注
)

// ==================== 正常事件 ====================

// TestCreateOrderEvent 验证零投注和带钱包操作 ID 的普通投注
func TestCreateOrderEvent(t *testing.T) {
	// 零投注, 无对应钱包操作
	e := newTestEvent(testCreate)
	checkRoundTrip(t, e)

	// 普通投注, 同时保留游戏局号和钱包操作 ID
	amount := int64(100)
	roundNo := "ROUND-001"
	walletID := uuid.New()

	e.CreateData.BetAmount = &amount
	e.CreateData.GameRoundNo = &roundNo
	e.CreateData.GameBetOperationID = &walletID

	checkRoundTrip(t, e)
}

// TestOrderChangeEvent 验证四种更新操作及盈利, 亏损和零输赢
func TestOrderChangeEvent(t *testing.T) {
	operations := []operationpb.OrderOperationType{
		testSettle,   // 结算
		testRollback, // 结算回滚
		testCancel,   // 取消投注
		testRestore,  // 恢复投注
	}

	// 验证各种订单更新事件
	for _, op := range operations {
		t.Run(op.String(), func(t *testing.T) {
			e := newTestEvent(op)
			e.OrderIndex = 2 // 批量请求中的第三个订单组

			checkRoundTrip(t, e)
		})
	}

	// 默认结算样例为零输赢, 额外验证盈利和亏损
	for _, amount := range []int64{100, -100} {
		e := newTestEvent(testSettle)
		e.Change.MemberWinLoss = &amount

		checkRoundTrip(t, e)
	}
}

// ==================== 事件结构与解码 ====================

// TestOrderEventJSON 验证创建数据与可变状态的 JSON 层级
func TestOrderEventJSON(t *testing.T) {
	operations := []operationpb.OrderOperationType{
		testCreate,   // 创建投注
		testSettle,   // 结算
		testRollback, // 结算回滚
		testCancel,   // 取消投注
		testRestore,  // 恢复投注
	}

	for _, op := range operations {
		t.Run(op.String(), func(t *testing.T) {
			// 获取 Producer 实际编码后的 JSON 数据
			fields := encodedFields(t, newTestEvent(op))
			change := objectField(t, fields, "change")

			// change 只包含变更后的四个可变字段
			if len(change) != 4 {
				t.Fatalf("unexpected change fields: %v", change)
			}

			for _, key := range []string{
				"version",
				"status",
				"member_win_loss",
				"settled_at",
			} {
				if _, ok := change[key]; !ok {
					t.Fatalf("missing change.%s", key)
				}
			}

			// 未结算时 Producer 必须显式输出两个 null
			if op != testSettle && (change["member_win_loss"] != nil || change["settled_at"] != nil) {
				t.Fatalf("unexpected settlement data: %v", change)
			}

			// 仅创建投注时携带顶层 create_data
			if op == testCreate {
				objectField(t, fields, "create_data")
			} else if _, ok := fields["create_data"]; ok {
				t.Fatal("unexpected create_data")
			}

			// 事件不能携带旧回执和 RPC 执行结果
			for _, key := range []string{
				"operation",
				"request_hash",
				"last_order_operation_id",
				"operation_status",
				"error_code",
			} {
				if _, ok := fields[key]; ok {
					t.Fatalf("unexpected field %s", key)
				}
			}
		})
	}
}

// TestDecodeNestedCreateData 验证旧的嵌套结构无法替代顶层创建数据
func TestDecodeNestedCreateData(t *testing.T) {
	fields := encodedFields(t, newTestEvent(testCreate))
	change := objectField(t, fields, "change")

	// 将创建数据移回旧位置
	change["create_data"] = objectField(t, fields, "create_data")
	delete(fields, "create_data")

	// 缺失顶层创建数据时必须解码失败
	if _, err := Decode(marshalJSON(t, fields)); err == nil {
		t.Fatal("expected missing top-level create_data to be rejected")
	}
}

// TestDecodeOrderEventFields 验证必填字段和可清空字段的解码规则
func TestDecodeOrderEventFields(t *testing.T) {
	tests := []struct {
		op       operationpb.OrderOperationType // 事件操作类型
		path     string                         // JSON 字段路径
		allowNil bool                           // 是否允许缺失或为 null
	}{
		// 事件基础信息
		{testCreate, "change", false},
		{testSettle, "change", false},
		{testCreate, "request_id", false},
		{testCreate, "order_index", false},
		{testCreate, "operation_index", false},

		// 创建投注必须包含创建数据及投注金额
		{testCreate, "create_data", false},
		{testCreate, "create_data.bet_amount", false},

		// 已结算必须同时提供净输赢和结算时间
		{testSettle, "change.member_win_loss", false},
		{testSettle, "change.settled_at", false},

		// 创建投注后为待结算
		{testCreate, "change.member_win_loss", true},
		{testCreate, "change.settled_at", true},

		// 结算回滚后清空结算数据
		{testRollback, "change.member_win_loss", true},
		{testRollback, "change.settled_at", true},

		// 已取消订单不保留结算数据
		{testCancel, "change.member_win_loss", true},
		{testCancel, "change.settled_at", true},

		// 恢复投注后为待结算
		{testRestore, "change.member_win_loss", true},
		{testRestore, "change.settled_at", true},
	}

	for _, tt := range tests {
		// 每个字段分别测试缺失和显式 null
		for _, mode := range []string{"missing", "null"} {
			name := tt.op.String() + "/" + tt.path + "/" + mode

			t.Run(name, func(t *testing.T) {
				// 构造合法事件并修改指定 JSON 字段
				e := newTestEvent(tt.op)
				data := changeJSONField(t, e, tt.path, mode)

				got, err := Decode(data)

				// 必填字段缺失或为 null 时必须解码失败
				if !tt.allowNil {
					if err == nil {
						t.Fatal("expected decode error")
					}

					return
				}

				// 允许为空的字段应当正常解码
				if err != nil {
					t.Fatal(err)
				}

				// 缺失和显式 null 应得到相同的订单变更结果
				if !reflect.DeepEqual(got, e) {
					t.Fatalf("unexpected decoded event: %s", data)
				}
			})
		}
	}
}

// ==================== 非法事件 ====================

// TestInvalidOrderEvent 验证编码和解码都能拦截非法事件
func TestInvalidOrderEvent(t *testing.T) {
	tests := []struct {
		name   string                         // 测试场景
		op     operationpb.OrderOperationType // 原始操作类型
		change func(*OrderEvent)              // 构造非法事件
	}{
		// ==================== 事件基础信息 ====================

		{"unsupported schema", testCreate, func(e *OrderEvent) {
			e.SchemaVersion++
		}},
		{"missing operator", testCreate, func(e *OrderEvent) {
			e.OperatorCode = ""
		}},
		{"missing order number", testCreate, func(e *OrderEvent) {
			e.OrderNo = ""
		}},
		{"missing request ID", testCreate, func(e *OrderEvent) {
			e.RequestID = uuid.Nil
		}},
		{"invalid time", testCreate, func(e *OrderEvent) {
			e.OccurredAt = 0
		}},
		{"missing change", testCreate, func(e *OrderEvent) {
			e.Change = nil
		}},

		// ==================== 请求位置 ====================

		{"negative order index", testCreate, func(e *OrderEvent) {
			e.OrderIndex = -1
		}},
		{"order index overflow", testCreate, func(e *OrderEvent) {
			e.OrderIndex = 100
		}},
		{"negative operation index", testSettle, func(e *OrderEvent) {
			e.OperationIndex = -1
		}},
		{"operation index overflow", testSettle, func(e *OrderEvent) {
			e.OperationIndex = 10
		}},

		// ==================== 操作类型与订单状态 ====================

		{"unknown operation", testRollback, func(e *OrderEvent) {
			e.OperationType = 99
		}},
		{"unknown status", testCreate, func(e *OrderEvent) {
			e.Change.Status = 99
		}},
		{"wrong cancel status", testCancel, func(e *OrderEvent) {
			// 取消投注后不能为待结算
			e.Change.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT
		}},

		// ==================== 创建投注与版本约束 ====================

		{"create not first", testCreate, func(e *OrderEvent) {
			e.OperationIndex = 1
		}},
		{"invalid create version", testCreate, func(e *OrderEvent) {
			e.Change.Version = 2
		}},
		{"invalid update version", testSettle, func(e *OrderEvent) {
			e.Change.Version = 1
		}},
		{"missing create data", testCreate, func(e *OrderEvent) {
			e.CreateData = nil
		}},
		{"unexpected create data", testSettle, func(e *OrderEvent) {
			e.CreateData = newTestEvent(testCreate).CreateData
		}},

		// ==================== 会员及游戏关联信息 ====================

		{"missing member", testCreate, func(e *OrderEvent) {
			e.CreateData.MemberGlobalID = uuid.Nil
		}},
		{"missing provider", testCreate, func(e *OrderEvent) {
			e.CreateData.ProviderCode = ""
		}},
		{"missing category", testCreate, func(e *OrderEvent) {
			e.CreateData.CategoryCode = ""
		}},
		{"missing game", testCreate, func(e *OrderEvent) {
			e.CreateData.GameCode = ""
		}},

		// ==================== 投注信息 ====================

		{"missing bet", testCreate, func(e *OrderEvent) {
			e.CreateData.BetAmount = nil
		}},
		{"negative bet", testCreate, func(e *OrderEvent) {
			*e.CreateData.BetAmount = -1
		}},
		{"invalid bet time", testCreate, func(e *OrderEvent) {
			e.CreateData.BetAt = 0
		}},
		{"invalid wallet ID", testCreate, func(e *OrderEvent) {
			e.CreateData.GameBetOperationID = new(uuid.UUID)
		}},

		// ==================== 结算信息 ====================

		{"missing win loss", testSettle, func(e *OrderEvent) {
			e.Change.MemberWinLoss = nil
		}},
		{"missing settled time", testSettle, func(e *OrderEvent) {
			e.Change.SettledAt = nil
		}},
		{"invalid settled time", testSettle, func(e *OrderEvent) {
			*e.Change.SettledAt = 0
		}},
		{"win loss after rollback", testRollback, func(e *OrderEvent) {
			e.Change.MemberWinLoss = new(int64)
		}},
		{"settled time after cancel", testCancel, func(e *OrderEvent) {
			e.Change.SettledAt = &e.OccurredAt
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 构造非法订单事件
			e := newTestEvent(tt.op)
			tt.change(&e)

			// Producer 必须在发送前拦截非法事件
			if _, err := Encode(e); err == nil {
				t.Error("expected encode error")
			}

			// 绕过 Encode, 模拟 Consumer 收到非法事件
			if _, err := Decode(marshalJSON(t, e)); err == nil {
				t.Error("expected decode error")
			}
		})
	}
}

// ==================== 测试辅助函数 ====================

// checkRoundTrip 验证事件编解码前后的业务数据一致
func checkRoundTrip(t *testing.T, e OrderEvent) {
	t.Helper()

	// 编码事件
	data, err := Encode(e)
	if err != nil {
		t.Fatal(err)
	}

	// 解码事件
	got, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	// 验证编解码前后的数据一致性
	if !reflect.DeepEqual(got, e) {
		t.Fatalf("event mismatch: %s", data)
	}
}

// encodedFields 将 Producer 输出转换为可修改的 JSON 对象
func encodedFields(t *testing.T, e OrderEvent) map[string]any {
	t.Helper()

	data, err := Encode(e)
	if err != nil {
		t.Fatal(err)
	}

	// 保留原始数字精度
	var fields map[string]any

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	if err := decoder.Decode(&fields); err != nil {
		t.Fatal(err)
	}

	return fields
}

// objectField 获取指定的 JSON 对象
func objectField(t *testing.T, fields map[string]any, key string) map[string]any {
	t.Helper()

	obj, ok := fields[key].(map[string]any)
	if !ok {
		t.Fatalf("missing or invalid object %s", key)
	}

	return obj
}

// changeJSONField 在合法事件中删除指定字段或将其设为 null
func changeJSONField(t *testing.T, e OrderEvent, path, mode string) []byte {
	t.Helper()

	fields := encodedFields(t, e)
	parent := fields
	key := path

	// 处理顶层字段和下一层字段
	if group, field, found := strings.Cut(path, "."); found {
		parent = objectField(t, fields, group)
		key = field
	}

	// 确认原始事件包含该字段
	if _, ok := parent[key]; !ok {
		t.Fatalf("missing original field %s", path)
	}

	// 修改指定字段
	switch mode {
	case "missing":
		delete(parent, key)

	case "null":
		parent[key] = nil

	default:
		t.Fatalf("unknown mode %s", mode)
	}

	return marshalJSON(t, fields)
}

// marshalJSON 直接生成测试 JSON, 绕过 Encode 的业务校验
func marshalJSON(t *testing.T, v any) []byte {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// newTestEvent 构造五种操作各自对应的合法事件
func newTestEvent(op operationpb.OrderOperationType) OrderEvent {
	e := OrderEvent{
		SchemaVersion: CurrentSchemaVersion, // 事件协议版本
		OperatorCode:  "OP_TEST",            // 所属厅业务编码
		OrderNo:       "ORDER-001",          // P9 内部订单号
		OccurredAt:    1700000000000,        // 事件产生时间

		// 请求追踪
		RequestID:      uuid.New(), // 请求 ID
		OrderIndex:     0,          // 第一个订单组
		OperationIndex: 0,          // 第一项操作

		// 订单操作
		OperationType: op, // 本次操作类型

		// 订单数据
		Change: &OrderChange{}, // 变更后的订单状态
	}

	c := e.Change

	switch op {
	// 创建投注, 初始状态为待结算
	case testCreate:
		c.Version = 1
		c.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT

		e.CreateData = &OrderCreateData{
			MemberGlobalID: uuid.New(), // 会员全局唯一标识

			// 游戏关联信息
			ProviderCode: "P001", // 游戏厂商编码
			CategoryCode: "C001", // 游戏分类编码
			GameCode:     "G001", // 游戏编码

			// 投注信息
			BetAmount: new(int64),   // 显式零投注
			BetAt:     e.OccurredAt, // 投注时间
		}

	// 结算, 净输赢为 0
	case testSettle:
		e.OperationIndex = 1 // 同组创建后立即结算

		c.Version = 2
		c.Status = orderpb.OrderStatus_ORDER_STATUS_SETTLED
		c.MemberWinLoss = new(int64)

		settledAt := e.OccurredAt
		c.SettledAt = &settledAt

	// 结算回滚, 清空结算数据
	case testRollback:
		c.Version = 3
		c.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT

	// 取消投注, 订单变为已取消
	case testCancel:
		c.Version = 4
		c.Status = orderpb.OrderStatus_ORDER_STATUS_CANCELED

	// 恢复投注, 订单恢复为待结算
	case testRestore:
		c.Version = 5
		c.Status = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT
	}

	return e
}
