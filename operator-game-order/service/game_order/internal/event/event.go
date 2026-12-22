package event

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// CurrentSchemaVersion 当前订单事件协议版本
const CurrentSchemaVersion = 1

// ==================== 订单变更事件 ====================

// OrderEvent 记录一次成功的订单变更
type OrderEvent struct {
	SchemaVersion int    `json:"schema_version"` // 事件协议版本
	OperatorCode  string `json:"operator_code"`  // 所属厅业务编码
	OrderNo       string `json:"order_no"`       // P9 内部订单号
	OccurredAt    int64  `json:"occurred_at"`    // 事件产生时间, Unix 毫秒

	// 请求追踪
	RequestID      uuid.UUID `json:"request_id"`      // 本次 RPC 请求 ID
	OrderIndex     int       `json:"order_index"`     // 订单组下标, 单订单为 0
	OperationIndex int       `json:"operation_index"` // 组内操作下标, 从 0 开始

	// 订单操作
	OperationType operationpb.OrderOperationType `json:"operation_type"` // 本次操作类型

	// 订单数据
	CreateData *OrderCreateData `json:"create_data,omitempty"` // 不可变数据, 仅创建投注时携带
	Change     *OrderChange     `json:"change"`                // 可变状态, 每次操作均携带
}

// OrderCreateData 保存创建投注时确定的不可变数据
type OrderCreateData struct {
	MemberGlobalID uuid.UUID `json:"member_global_id"` // 会员全局唯一标识

	// 游戏关联信息
	ProviderCode string  `json:"provider_code"`           // 游戏厂商编码
	CategoryCode string  `json:"category_code"`           // 游戏分类编码
	GameCode     string  `json:"game_code"`               // 游戏编码
	GameRoundNo  *string `json:"game_round_no,omitempty"` // 游戏局号

	// 投注信息
	BetAmount          *int64     `json:"bet_amount"`                      // 投注金额, 必传且允许为 0
	GameBetOperationID *uuid.UUID `json:"game_bet_operation_id,omitempty"` // GameBet 钱包操作 ID
	BetAt              int64      `json:"bet_at"`                          // 投注时间, Unix 毫秒
}

// OrderChange 保存本次操作后的完整可变状态
type OrderChange struct {
	Version       int64               `json:"version"`         // 订单状态版本号
	Status        orderpb.OrderStatus `json:"status"`          // 当前订单状态
	MemberWinLoss *int64              `json:"member_win_loss"` // 会员净输赢, 未结算时为 null
	SettledAt     *int64              `json:"settled_at"`      // 结算时间, Unix 毫秒, 未结算时为 null
}

// ==================== 事件编解码 ====================

// Encode 校验并编码订单事件
func Encode(e OrderEvent) ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}

	return json.Marshal(e)
}

// Decode 解码并校验订单事件
func Decode(data []byte) (OrderEvent, error) {
	// 下标 0 有效, 使用 -1 识别缺失或为 null 的下标
	e := OrderEvent{
		OrderIndex:     -1, // 订单组下标
		OperationIndex: -1, // 组内操作下标
	}

	if err := json.Unmarshal(data, &e); err != nil {
		return OrderEvent{}, fmt.Errorf("decode order event: %w", err)
	}

	if err := e.validate(); err != nil {
		return OrderEvent{}, err
	}

	return e, nil
}

// ==================== 事件校验 ====================

// validate 校验事件基础信息及订单变更结果
func (e OrderEvent) validate() error {
	// 校验事件协议版本
	if e.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("event: unsupported schema version %d", e.SchemaVersion)
	}

	// 校验订单唯一标识
	if e.OperatorCode == "" || e.OrderNo == "" {
		return fmt.Errorf("event: invalid order key")
	}

	if e.RequestID == uuid.Nil {
		return fmt.Errorf("event: missing request ID")
	}

	if e.OccurredAt <= 0 {
		return fmt.Errorf("event: invalid occurred_at")
	}

	// 单次请求最多 100 个订单组, 每组最多 10 项操作
	if e.OrderIndex < 0 || e.OrderIndex >= 100 || e.OperationIndex < 0 || e.OperationIndex >= 10 {
		return fmt.Errorf("event: invalid position [%d][%d]", e.OrderIndex, e.OperationIndex)
	}

	// 所有成功事件都必须包含订单变更结果
	if e.Change == nil {
		return fmt.Errorf("event: missing order change")
	}

	// 校验操作类型与变更后的订单状态
	if err := e.Change.validateStatus(e.OperationType); err != nil {
		return err
	}

	// 创建投注必须是组内首项, 初始版本为 1
	if e.OperationType == operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER {
		if e.OperationIndex != 0 || e.Change.Version != 1 {
			return fmt.Errorf("event: invalid order creation")
		}

		// 创建投注必须包含不可变数据
		if e.CreateData == nil {
			return fmt.Errorf("event: missing create_data")
		}

		return e.CreateData.validate()
	}

	// 更新订单不能携带创建数据
	if e.CreateData != nil {
		return fmt.Errorf("event: unexpected create_data")
	}

	// 更新订单后的版本必须大于 1
	if e.Change.Version <= 1 {
		return fmt.Errorf("event: invalid update version %d", e.Change.Version)
	}

	return nil
}

// validateStatus 校验操作后的订单状态及结算数据
func (c *OrderChange) validateStatus(op operationpb.OrderOperationType) error {
	var expectedStatus orderpb.OrderStatus

	switch op {
	// 创建投注, 结算回滚和恢复投注后均为待结算
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER,
		operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT,
		operationpb.OrderOperationType_ORDER_OPERATION_TYPE_RESTORE_BET:
		expectedStatus = orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT

	// 结算后为已结算
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER:
		expectedStatus = orderpb.OrderStatus_ORDER_STATUS_SETTLED

	// 取消投注后为已取消
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET:
		expectedStatus = orderpb.OrderStatus_ORDER_STATUS_CANCELED

	default:
		return fmt.Errorf("event: unknown operation type %d", op)
	}

	// 操作类型必须与变更后的订单状态一致
	if c.Status != expectedStatus {
		return fmt.Errorf("event: invalid status %d for operation %d", c.Status, op)
	}

	// 已结算必须包含净输赢和结算时间, 净输赢允许为 0
	if c.Status == orderpb.OrderStatus_ORDER_STATUS_SETTLED {
		if c.MemberWinLoss == nil || c.SettledAt == nil || *c.SettledAt <= 0 {
			return fmt.Errorf("event: invalid settlement data")
		}

		return nil
	}

	// 待结算和已取消不能保留任何结算数据
	if c.MemberWinLoss != nil || c.SettledAt != nil {
		return fmt.Errorf("event: unexpected settlement data")
	}

	return nil
}

// validate 校验创建投注时的必填信息
func (d *OrderCreateData) validate() error {
	// 校验会员信息
	if d.MemberGlobalID == uuid.Nil {
		return fmt.Errorf("event: missing member_global_id")
	}

	// 校验游戏关联信息
	if d.ProviderCode == "" || d.CategoryCode == "" || d.GameCode == "" {
		return fmt.Errorf("event: missing game information")
	}

	// 零投注有效, 缺失和 null 均不允许
	if d.BetAmount == nil || *d.BetAmount < 0 {
		return fmt.Errorf("event: missing or invalid bet_amount")
	}

	if d.BetAt <= 0 {
		return fmt.Errorf("event: invalid bet_at")
	}

	// 提供钱包操作 ID 时必须有效
	if d.GameBetOperationID != nil && *d.GameBetOperationID == uuid.Nil {
		return fmt.Errorf("event: invalid game bet operation ID")
	}

	return nil
}
