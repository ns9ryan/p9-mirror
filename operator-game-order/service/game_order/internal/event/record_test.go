package event

import (
	"reflect"
	"testing"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
)

// TestOrderRecord 验证同一订单的五种操作使用相同 Key
func TestOrderRecord(t *testing.T) {
	operations := []operationpb.OrderOperationType{
		testCreate,   // 创建投注
		testSettle,   // 结算
		testRollback, // 结算回滚
		testCancel,   // 取消投注
		testRestore,  // 恢复投注
	}

	for _, op := range operations {
		t.Run(op.String(), func(t *testing.T) {
			e := newTestEvent(op)

			// 生成 Kafka 消息
			key, value, err := EncodeRecord(e)
			if err != nil {
				t.Fatal(err)
			}

			// 同一订单的所有操作必须使用相同 Key
			if string(key) != "7:OP_TESTORDER-001" {
				t.Fatalf("unexpected key %q", key)
			}

			// 验证消息解码结果
			got, err := DecodeRecord(key, value)
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, e) {
				t.Fatal("order event changed after round trip")
			}
		})
	}
}

// TestRecordKey 验证跨厅同号及字段拼接边界
func TestRecordKey(t *testing.T) {
	tests := []struct {
		operatorCode string // 厅编码
		orderNo      string // 订单号
		want         string // 预期消息 Key
	}{
		// 不同厅使用相同订单号
		{"OP01", "100001", "4:OP01100001"},
		{"OP02", "100001", "4:OP02100001"},

		// 直接拼接时可能产生相同字符串
		{"OP", "123", "2:OP123"},
		{"OP1", "23", "3:OP123"},

		// 多字节字符及特殊分隔符
		{"A厅", ":007", "4:A厅:007"},
	}

	for _, tt := range tests {
		e := newTestEvent(testCreate)
		e.OperatorCode = tt.operatorCode
		e.OrderNo = tt.orderNo

		key, _, err := EncodeRecord(e)
		if err != nil {
			t.Fatal(err)
		}

		if string(key) != tt.want {
			t.Fatalf("got %q, want %q", key, tt.want)
		}
	}
}

// TestInvalidOrderRecord 验证非法订单标识和错误消息均被拦截
func TestInvalidOrderRecord(t *testing.T) {
	e := newTestEvent(testCreate)

	key, value, err := EncodeRecord(e)
	if err != nil {
		t.Fatal(err)
	}

	// 消息 Key 缺失或与事件中的订单不一致
	for _, badKey := range []string{
		"",                   // 缺少 Key
		"7:OP_ELSEORDER-001", // 厅编码不一致
		"7:OP_TESTORDER-002", // 订单号不一致
	} {
		if _, err := DecodeRecord([]byte(badKey), value); err == nil {
			t.Fatalf("accepted invalid key %q", badKey)
		}
	}

	// 消息 Value 为空
	if _, err := DecodeRecord(key, nil); err == nil {
		t.Fatal("accepted empty value")
	}

	// 订单号包含非法 UTF-8 字节
	e.OrderNo = "\xff"

	if _, _, err := EncodeRecord(e); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}
