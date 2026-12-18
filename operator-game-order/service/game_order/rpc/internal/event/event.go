package event

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// CurrentSchemaVersion 当前事件协议版本
const CurrentSchemaVersion = 1

// OrderEvent 游戏订单操作事件
type OrderEvent struct {
	SchemaVersion int    `json:"schema_version"` // 事件协议版本
	OperatorCode  string `json:"operator_code"`  // 所属厅业务编码
	OrderNo       string `json:"order_no"`       // P9内部订单号
	OccurredAt    int64  `json:"occurred_at"`    // 事件产生时间, Unix毫秒

	Operation OperationReceipt `json:"operation"`        // 本次操作回执
	Change    *OrderChange     `json:"change,omitempty"` // 订单变更结果
}

// OperationReceipt 游戏订单操作回执
type OperationReceipt struct {
	OrderOperationID uuid.UUID `json:"order_operation_id"` // 本次订单操作唯一标识
	RequestHash      string    `json:"request_hash"`       // 请求参数摘要

	OperationType   operationpb.OrderOperationType   `json:"operation_type"`   // 操作类型
	OperationStatus operationpb.OrderOperationStatus `json:"operation_status"` // 操作状态
	ErrorCode       operationpb.OperationErrorCode   `json:"error_code"`       // 操作错误码

	PreviousOperationID *uuid.UUID `json:"previous_operation_id,omitempty"` // 操作前的有效操作ID
	TargetOperationID   *uuid.UUID `json:"target_operation_id,omitempty"`   // 关联的目标操作ID
}

// OrderChange 游戏订单变更后的状态
type OrderChange struct {
	Version              int64               `json:"version"`                 // 订单状态版本号
	Status               orderpb.OrderStatus `json:"status"`                  // 当前订单状态
	MemberWinLoss        *int64              `json:"member_win_loss"`         // 会员净输赢
	SettledAt            *int64              `json:"settled_at"`              // 结算时间, Unix毫秒
	LastOrderOperationID *uuid.UUID          `json:"last_order_operation_id"` // 当前有效操作ID

	CreateData *OrderCreateData `json:"create_data,omitempty"` // 订单创建数据, 仅创建时存在
}

// OrderCreateData 游戏订单创建时的不可变数据
type OrderCreateData struct {
	MemberGlobalID uuid.UUID `json:"member_global_id"` // 会员全局唯一标识

	// 游戏关联信息
	ProviderCode string  `json:"provider_code"`           // 游戏厂商编码
	CategoryCode string  `json:"category_code"`           // 游戏分类编码
	GameCode     string  `json:"game_code"`               // 游戏编码
	GameRoundNo  *string `json:"game_round_no,omitempty"` // 游戏局号

	// 投注信息
	BetAmount          int64      `json:"bet_amount"`                      // 投注金额
	GameBetOperationID *uuid.UUID `json:"game_bet_operation_id,omitempty"` // GameBet钱包操作唯一标识
	BetAt              int64      `json:"bet_at"`                          // 投注时间, Unix毫秒
}

// Encode 校验并编码订单事件
func Encode(e OrderEvent) ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}

	return json.Marshal(e)
}

// Decode 解码并校验订单事件
func Decode(data []byte) (OrderEvent, error) {
	var e OrderEvent

	if err := json.Unmarshal(data, &e); err != nil {
		return OrderEvent{}, fmt.Errorf("decode order event: %w", err)
	}

	if err := e.validate(); err != nil {
		return OrderEvent{}, err
	}

	return e, nil
}

// validate 校验事件协议及结构一致性
func (e OrderEvent) validate() error {
	// 校验事件基础信息
	if e.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("event: unsupported schema version %d", e.SchemaVersion)
	}

	if e.OperatorCode == "" || e.OrderNo == "" {
		return fmt.Errorf("event: invalid order key")
	}

	if e.OccurredAt <= 0 {
		return fmt.Errorf("event: invalid occurred time")
	}

	// 校验操作回执
	if e.Operation.OrderOperationID == uuid.Nil || e.Operation.RequestHash == "" {
		return fmt.Errorf("event: invalid operation receipt")
	}

	// 操作类型必须在创建订单至系统异常补偿的范围内
	if e.Operation.OperationType < operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER ||
		e.Operation.OperationType > operationpb.OrderOperationType_ORDER_OPERATION_TYPE_COMPENSATE_OPERATION {
		return fmt.Errorf("event: invalid operation type")
	}

	// 校验操作结果与订单变更的一致性
	switch e.Operation.OperationStatus {
	// 操作成功
	case operationpb.OrderOperationStatus_ORDER_OPERATION_STATUS_SUCCEEDED:
		if e.Change == nil {
			return fmt.Errorf("event: successful operation requires order change")
		}

		// 成功操作不允许携带错误码
		if e.Operation.ErrorCode != operationpb.OperationErrorCode_OPERATION_ERROR_CODE_UNSPECIFIED {
			return fmt.Errorf("event: successful operation cannot contain error code")
		}

	// 永久业务拒绝
	case operationpb.OrderOperationStatus_ORDER_OPERATION_STATUS_REJECTED:
		if e.Change != nil {
			return fmt.Errorf("event: rejected operation cannot change order")
		}

		// 拒绝操作必须携带具体错误码
		if e.Operation.ErrorCode == operationpb.OperationErrorCode_OPERATION_ERROR_CODE_UNSPECIFIED {
			return fmt.Errorf("event: rejected operation requires error code")
		}

		// 永久业务拒绝仅记录操作回执, 无需校验订单变更
		return nil

	// 不支持的操作状态
	default:
		return fmt.Errorf("event: invalid operation status")
	}

	// 校验订单变更信息
	if e.Change.Version <= 0 {
		return fmt.Errorf("event: invalid order version")
	}

	// 订单状态必须在待结算至已作废的范围内
	if e.Change.Status < orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT ||
		e.Change.Status > orderpb.OrderStatus_ORDER_STATUS_VOIDED {
		return fmt.Errorf("event: invalid order status")
	}

	// 创建订单
	if e.Operation.OperationType == operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER {
		// 创建事件必须包含订单创建数据, 初始版本为1
		if e.Change.CreateData == nil || e.Change.Version != 1 {
			return fmt.Errorf("event: invalid order creation change")
		}
	} else {
		// 更新事件不包含订单创建数据, 状态版本必须大于1
		if e.Change.CreateData != nil || e.Change.Version <= 1 {
			return fmt.Errorf("event: invalid order update change")
		}
	}

	return nil
}
