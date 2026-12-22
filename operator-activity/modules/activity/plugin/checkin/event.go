package checkin

import (
	"time"

	"oa.98ent.com/p9/common/xkafka/topic"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

const (
	// EventCheckIn 签到事件（来自 OperatorActivityCheckIn topic，触发基础奖励）
	EventCheckIn types.EventType = 1
	// EventDeposit 充值事件（来自 GameUserDepositOrderApproved topic，触发额外奖励判定）
	EventDeposit types.EventType = 2
	// EventBet 投注事件（来自 GameUserGameOrderSettled topic，触发额外奖励判定）
	EventBet types.EventType = 3
)

// Event 签到活动事件，覆盖签到/充值/投注三类触发
type Event struct {
	EventType    types.EventType
	OperatorCode string
	MemberID     int64
	OrderID      int64
	Amount       int64
	ClientType   int
	EventTime    time.Time

	// 仅 EventCheckIn 有值（来自 CheckInPayload）
	DayOfCycle  int
	CycleRound  int
	CalendarDay string
}

// GetOperatorCode 获取分站编码
func (e *Event) GetOperatorCode() string {
	if e == nil {
		return ""
	}
	return e.OperatorCode
}

// GetMemberID 获取会员 ID
func (e *Event) GetMemberID() int64 {
	if e == nil {
		return 0
	}
	return e.MemberID
}

// GetOrderID 获取订单 ID
func (e *Event) GetOrderID() int64 {
	if e == nil {
		return 0
	}
	return e.OrderID
}

// GetAmount 获取金额
func (e *Event) GetAmount() int64 {
	if e == nil {
		return 0
	}
	return e.Amount
}

// GetClientType 获取客户端类型
func (e *Event) GetClientType() int {
	if e == nil {
		return 0
	}
	return e.ClientType
}

// GetGameID 获取游戏 ID（签到活动无此维度，恒为 0）
func (e *Event) GetGameID() int64 { return 0 }

// GetEventTime 获取事件时间
func (e *Event) GetEventTime() time.Time {
	if e == nil {
		return time.Time{}
	}
	return e.EventTime
}

// GetEventType 获取事件类型
func (e *Event) GetEventType() types.EventType {
	if e == nil {
		return 0
	}
	return e.EventType
}

// GetDepositCount 获取充值次数（签到活动无此维度，恒为 0）
func (e *Event) GetDepositCount() int { return 0 }

// GetDayOfCycle 获取周期内第几天（仅 EventCheckIn 有值）
func (e *Event) GetDayOfCycle() int {
	if e == nil {
		return 0
	}
	return e.DayOfCycle
}

// GetCycleRound 获取周期轮次（仅 EventCheckIn 有值）
func (e *Event) GetCycleRound() int {
	if e == nil {
		return 0
	}
	return e.CycleRound
}

// GetCalendarDay 获取签到日历日期（仅 EventCheckIn 有值）
func (e *Event) GetCalendarDay() string {
	if e == nil {
		return ""
	}
	return e.CalendarDay
}

// buildEvent 解析三类 Kafka Payload → Event；不匹配的消息名返回 nil, nil
func buildEvent(payload types.Payload) (*Event, error) {
	switch payload.Name {
	case topic.OperatorActivityCheckIn:
		return buildCheckInEvent(payload)
	case topic.GameUserDepositOrderApproved:
		return buildDepositEvent(payload)
	case topic.GameUserGameOrderSettled:
		return buildBetEvent(payload)
	}
	return nil, nil
}

// buildCheckInEvent 解析签到事件
func buildCheckInEvent(payload types.Payload) (*Event, error) {
	var p types.CheckInPayload
	if err := payload.UnmarshalData(&p); err != nil {
		return nil, err
	}
	eventTime := time.Now()
	if payload.Timestamp > 0 {
		eventTime = time.UnixMilli(payload.Timestamp)
	}
	return &Event{
		EventType:    EventCheckIn,
		OperatorCode: p.OperatorCode,
		MemberID:     p.MemberID,
		DayOfCycle:   p.DayOfCycle,
		CycleRound:   p.CycleRound,
		CalendarDay:  p.CalendarDay,
		ClientType:   p.ClientType,
		EventTime:    eventTime,
	}, nil
}

// buildDepositEvent 解析充值事件
func buildDepositEvent(payload types.Payload) (*Event, error) {
	var p types.DepositPayload
	if err := payload.UnmarshalData(&p); err != nil {
		return nil, err
	}
	eventTime := time.Now()
	if payload.Timestamp > 0 {
		eventTime = time.UnixMilli(payload.Timestamp)
	}
	return &Event{
		EventType:    EventDeposit,
		OperatorCode: p.OperatorCode,
		MemberID:     p.MemberID,
		OrderID:      p.OrderID,
		Amount:       p.Amount,
		ClientType:   p.ClientType,
		EventTime:    eventTime,
	}, nil
}

// buildBetEvent 解析投注事件
func buildBetEvent(payload types.Payload) (*Event, error) {
	var p types.BetPayload
	if err := payload.UnmarshalData(&p); err != nil {
		return nil, err
	}
	eventTime := time.Now()
	if payload.Timestamp > 0 {
		eventTime = time.UnixMilli(payload.Timestamp)
	}
	return &Event{
		EventType:    EventBet,
		OperatorCode: p.OperatorCode,
		MemberID:     p.MemberID,
		OrderID:      p.OrderID,
		Amount:       p.Amount,
		ClientType:   p.ClientType,
		EventTime:    eventTime,
	}, nil
}
