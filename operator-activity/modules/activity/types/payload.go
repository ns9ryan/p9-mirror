package types

import (
	"encoding/json"
	"fmt"
)

// Payload Kafka 通用消息信封。业务字段只放在 Data。
type Payload struct {
	ID        string          `json:"id"`            // 消息 ID
	Name      string          `json:"name"`          // 事件名称，建议用 topic 常量
	Data      json.RawMessage `json:"data"`          // 业务体 JSON
	Timestamp int64           `json:"timestamp"`     // Unix 毫秒
	V         int             `json:"v"`             // schema 版本
	Ext       json.RawMessage `json:"ext,omitempty"` // 扩展，可选
}

// UnmarshalData 将 Data 解到业务结构。
func (p Payload) UnmarshalData(dest any) error {
	if len(p.Data) == 0 || string(p.Data) == "null" {
		return fmt.Errorf("payload: empty data")
	}
	if err := json.Unmarshal(p.Data, dest); err != nil {
		return fmt.Errorf("payload: unmarshal data: %w", err)
	}
	return nil
}

// UnmarshalExt 将 Ext 解到目标结构。
func (p Payload) UnmarshalExt(dest any) error {
	if len(p.Ext) == 0 || string(p.Ext) == "null" {
		return fmt.Errorf("payload: empty ext")
	}
	if err := json.Unmarshal(p.Ext, dest); err != nil {
		return fmt.Errorf("payload: unmarshal ext: %w", err)
	}
	return nil
}

// RegisterPayload Kafka 注册事件消息
type RegisterPayload struct {
	OperatorCode string `json:"operator_code"`
	MemberID     int64  `json:"member_id"`
	InviterID    int64  `json:"inviter_id"`
	PromoRefID   int64  `json:"promo_ref_id"`
	Timestamp    int64  `json:"timestamp"`
}

// DepositPayload Kafka 充值审核通过消息
type DepositPayload struct {
	OperatorCode string `json:"operator_code"`
	MemberID     int64  `json:"member_id"`
	OrderID      int64  `json:"order_id"`
	Amount       int64  `json:"amount"`
	ClientType   int    `json:"client_type"`
	Currency     string `json:"currency"`
	Timestamp    int64  `json:"timestamp"`
	DepositCount int    `json:"deposit_count"`
}

// BetPayload Kafka 投注事件消息
type BetPayload struct {
	OperatorCode string `json:"operator_code"`
	MemberID     int64  `json:"member_id"`
	OrderID      int64  `json:"order_id"`
	Amount       int64  `json:"amount"`
	GameID       int64  `json:"game_id"`
	ClientType   int    `json:"client_type"`
	Timestamp    int64  `json:"timestamp"`
}

// OrderCreatedPayload Kafka 活动奖励订单创建消息
type OrderCreatedPayload struct {
	OperatorCode string `json:"operator_code"` // 分站编码
	ActivityID   int64  `json:"activity_id"`   // 活动ID
	MemberID     int64  `json:"member_id"`     // 会员ID
	MemberCode   string `json:"member_code"`   // 会员编码
	GlobalID     string `json:"global_id"`     // 全局ID
	AgentID      int64  `json:"agent_id"`      // 代理ID
	OrderID      int64  `json:"order_id"`      // 订单ID
	OrderNo      string `json:"order_no"`      // 订单号
	OrderStatus  int    `json:"order_status"`  // 订单状态
	Amount       int64  `json:"amount"`        // 订单金额
	Timestamp    int64  `json:"timestamp"`     // 时间戳
}

// OrderPendingPayload Kafka 活动奖励订单待发放消息
type OrderPendingPayload struct {
	OperatorCode string `json:"operator_code"` // 分站编码
	ActivityID   int64  `json:"activity_id"`   // 活动ID
	MemberID     int64  `json:"member_id"`     // 会员ID
	MemberCode   string `json:"member_code"`   // 会员编码
	GlobalID     string `json:"global_id"`     // 全局ID
	AgentID      int64  `json:"agent_id"`      // 代理ID
	OrderID      int64  `json:"order_id"`      // 订单ID
	OrderNo      string `json:"order_no"`      // 订单号
	OrderStatus  int    `json:"order_status"`  // 订单状态
	Amount       int64  `json:"amount"`        // 订单金额
	Timestamp    int64  `json:"timestamp"`     // 时间戳
}

// CheckInPayload Kafka 签到事件消息（由签到 RPC 发布，引擎消费后建单派奖）
// 注意：引擎会加载所有进行中的签到活动并遍历处理，因此不需要指定 ActivityID
type CheckInPayload struct {
	OperatorCode string `json:"operator_code"` // 分站编码
	MemberID     int64  `json:"member_id"`     // 会员 ID
	CycleRound   int    `json:"cycle_round"`   // 第几个循环周期（从1开始）
	DayOfCycle   int    `json:"day_of_cycle"`  // 周期内第几天（1-based）
	CalendarDay  string `json:"calendar_day"`  // 签到日历日期（幂等键）
	ClientType   int    `json:"client_type"`   // 客户端类型
	Timestamp    int64  `json:"timestamp"`     // Unix 毫秒
}

// OrderPayoutPayload Kafka 活动奖励订单派发消息
type OrderPayoutPayload struct {
	OperatorCode string `json:"operator_code"` // 分站编码
	ActivityID   int64  `json:"activity_id"`   // 活动ID
	MemberID     int64  `json:"member_id"`     // 会员ID
	MemberCode   string `json:"member_code"`   // 会员编码
	GlobalID     string `json:"global_id"`     // 全局ID
	AgentID      int64  `json:"agent_id"`      // 代理ID
	OrderID      int64  `json:"order_id"`      // 订单ID
	OrderNo      string `json:"order_no"`      // 订单号
	OrderStatus  int    `json:"order_status"`  // 订单状态
	Amount       int64  `json:"amount"`        // 订单金额
	Timestamp    int64  `json:"timestamp"`     // 时间戳
}
