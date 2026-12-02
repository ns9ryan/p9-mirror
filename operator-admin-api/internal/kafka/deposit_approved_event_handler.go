package kafka

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/trace"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xkafka/topic"
)

// depositPayload 对应 operator-activity 侧消费的存款事件结构体，
// 字段和 json tag 须与消费端保持一致。
type depositPayload struct {
	OperatorCode   string    `json:"operator_code"`
	MemberID       int64     `json:"member_id"`
	MemberCode     string    `json:"member_code"`
	OrderID        int64     `json:"order_id"`
	OrderNo        string    `json:"order_no"`
	Amount         int64     `json:"amount"`
	ClientType     int       `json:"client_type"`
	Currency       string    `json:"currency"`
	Timestamp      int64     `json:"timestamp"`
	DepositCount   int       `json:"deposit_count"`
	EventType      string    `json:"event_type"`
	OccurredAt     time.Time `json:"occurred_at"`
	PublishedAt    time.Time `json:"published_at"`
	TraceID        string    `json:"trace_id"`
	MemberGlobalID string    `json:"member_global_id"`
	Udid           string    `json:"udid"`
	DeviceType     string    `json:"device_type"` // 客户端设备类型

}

// DepositApprovedEventInput 存款审核通过事件的输入参数。
type DepositApprovedEventInput struct {
	OperatorCode         string
	MemberID             int64
	MemberCode           string
	OrderID              int64
	OrderNo              string
	Amount               int64
	ActualReceivedAmount int64
	Currency             string
	DepositCount         int
	ClientType           int
	MemberGlobalID       string
}

// PublishDepositOrderApprovedEvent 发布存款订单审核通过事件到 Kafka。
// 对应 operator-activity 充值活动插件消费的 topic。
func (h *EventHandler) PublishDepositOrderApprovedEvent(ctx context.Context, in DepositApprovedEventInput) {
	if h.producer == nil {
		h.Errorf("[活动事件] Kafka 生产者未配置，跳过发送存款审核通过事件: member_id=%d order_id=%d", in.MemberID, in.OrderID)
		return
	}

	now := time.Now()
	data := depositPayload{
		OperatorCode:   in.OperatorCode,
		MemberID:       in.MemberID,
		MemberCode:     in.MemberCode,
		OrderID:        in.OrderID,
		OrderNo:        in.OrderNo,
		Amount:         in.ActualReceivedAmount,
		ClientType:     in.ClientType,
		Currency:       in.Currency,
		Timestamp:      now.UnixMilli(),
		DepositCount:   in.DepositCount,
		EventType:      string(topic.GameUserDepositOrderApproved),
		OccurredAt:     now,
		PublishedAt:    now,
		TraceID:        trace.TraceIDFromContext(ctx),
		MemberGlobalID: in.MemberGlobalID,
		Udid:           ctxdata.UdidFromCtx(ctx),
		DeviceType:     ctxdata.UserAgentFromCtx(ctx), // 客户端设备类型
	}

	if err := h.producer.PublishData(ctx, topic.GameUserDepositOrderApproved, in.OperatorCode, data); err != nil {
		h.Errorf("[活动事件] 发送存款审核通过事件失败: member_id=%d order_id=%d err=%v", in.MemberID, in.OrderID, err)
		return
	}
	h.Infof("[活动事件] 成功发送存款审核通过事件: member_id=%d order_id=%d deposit_count=%d", in.MemberID, in.OrderID, in.DepositCount)
}
