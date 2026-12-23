// Package sender 提交已到期通知并查询调度持久化结果，只有分站保存回执才确认成功。
package sender

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	entnotice "oa.98ent.com/p9/platform-message/rpc/ent/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent/noticedelivery"
	"oa.98ent.com/p9/platform-message/rpc/ent/predicate"
	"oa.98ent.com/p9/platform-message/rpc/internal/dispatchws"
)

const (
	reconcileInterval = 30 * time.Second       // 空闲补漏；正常任务由保存和连接就绪信号唤醒。
	batchPause        = 100 * time.Millisecond // 批次之间让步，避免积压或重复信号持续查库。
	leaseDuration     = time.Minute            // 单条处理最多 30 秒，进程退出后占用最多保留 1 分钟。
)

var errInvalidNotice = errors.New("已保存的通知内容或发送时间无效")

// Config 后台发送开关，默认关闭；仅建立 WS 连接不会自动开始发送。
type Config struct {
	Enabled bool `json:",optional"` // true 后扫描并写入投递状态，须同时启用 DispatchWS。
}

// Sender 使用已有数据库和后台 WS 客户端，不另外初始化服务依赖。
type Sender struct {
	db      *ent.Client
	client  *dispatchws.Client
	wake    <-chan struct{} // 只合并触发，重试期限不保存在内存信号中。
	running atomic.Bool     // 同一实例只运行一个发送后台。
}

// NewSender 复用本服务数据库和已建立的调度连接。
func NewSender(db *ent.Client, client *dispatchws.Client, wake ...<-chan struct{}) *Sender {
	var signal <-chan struct{}
	if len(wake) > 0 {
		signal = wake[0]
	}
	return &Sender{
		db:     db,     // 本服务投递记录。
		client: client, // 通知服务自己的 WS 连接。
		wake:   signal, // 与本服务保存入口共用，不创建跨服务连接。
	}
}

// Run 恢复持久化任务，保存后唤醒、按库中时间重试，空闲30秒补漏；原WS离线不领取。
func (s *Sender) Run(ctx context.Context) {
	if !s.running.CompareAndSwap(false, true) {
		return
	}
	defer s.running.Store(false)
	for ctx.Err() == nil {
		delay, err := s.dispatchRound(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logx.WithContext(ctx).Errorw("处理通知投递失败，5秒后重试", logx.Field("error", err))
			if !waitSender(ctx, 5*time.Second, nil, nil) {
				return
			}
			continue
		}
		if !waitSender(ctx, batchPause, nil, nil) {
			return
		}
		if !waitSender(ctx, delay, s.wake, s.client.Changes()) {
			return
		}
	}
}

// dispatchRound 查询与提交保持原顺序，已有回执等待不会因新通知或重连被提前重发。
func (s *Sender) dispatchRound(ctx context.Context) (time.Duration, error) {
	if !s.client.Connected() {
		return reconcileInterval, nil
	}
	if err := s.confirmBatch(ctx); err != nil {
		return 0, err
	}
	if err := s.sendBatch(ctx); err != nil {
		return 0, err
	}
	return s.nextDelay(ctx)
}

// waitSender 信号可合并，nil信号用于批次让步和故障退避；退出时停止定时器。
func waitSender(ctx context.Context, delay time.Duration, wake, connected <-chan struct{}) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return ctx.Err() == nil
	case <-connected:
		return ctx.Err() == nil
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// nextDelay 只查询最近可处理的一条投递；发送、回执和租约均以持久化期限为准。
func (s *Sender) nextDelay(ctx context.Context) (time.Duration, error) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	until := time.Now().UTC().Add(reconcileInterval) // 仅查询下一次低频检查之前的候选。
	row, err := s.db.NoticeDelivery.Query().
		Where(
			noticedelivery.HasNoticeWith(entnotice.TypeEQ(entnotice.TypeOfficial)),
			noticedelivery.Or(
				noticedelivery.And(noticedelivery.StatusIn(0, 2), noticedelivery.NextAttemptAtLTE(until)),
				noticedelivery.And(noticedelivery.StatusEQ(1), noticedelivery.AckDeadlineAtLTE(until)),
			),
			noticedelivery.Or(noticedelivery.LeaseUntilIsNil(), noticedelivery.LeaseUntilLTE(until)),
		).
		Select(noticedelivery.FieldID, noticedelivery.FieldStatus, noticedelivery.FieldNextAttemptAt,
			noticedelivery.FieldAckDeadlineAt, noticedelivery.FieldLeaseUntil).
		Unique(false).
		Order(func(selector *sql.Selector) {
			// PostgreSQL按当前阶段的处理时间及占用截止的较晚者排序，避免租约遮挡其他任务。
			selector.OrderExpr(sql.ExprFunc(func(b *sql.Builder) {
				b.WriteString("GREATEST(CASE WHEN ").
					Ident(selector.C(noticedelivery.FieldStatus)).
					WriteString(" = 1 THEN ").
					Ident(selector.C(noticedelivery.FieldAckDeadlineAt)).
					WriteString(" ELSE ").
					Ident(selector.C(noticedelivery.FieldNextAttemptAt)).
					WriteString(" END, ").
					Ident(selector.C(noticedelivery.FieldLeaseUntil)).
					WriteString(") ASC NULLS FIRST")
			}))
		}).
		First(callCtx)
	if ent.IsNotFound(err) {
		return reconcileInterval, nil
	}
	if err != nil {
		return 0, err
	}
	return deliveryDelay(row, time.Now().UTC()), nil // 扣除本次查询耗时。
}

// deliveryDelay 不越过发送、回执及租约期限；已到期积压仍按有限批次处理。
func deliveryDelay(row *ent.NoticeDelivery, now time.Time) time.Duration {
	due := row.NextAttemptAt
	if row.Status == 1 {
		due = row.AckDeadlineAt
	}
	next := now
	if due != nil && due.After(next) {
		next = *due
	}
	if row.LeaseUntil != nil && row.LeaseUntil.After(next) {
		next = *row.LeaseUntil
	}
	return min(max(next.Sub(now), batchPause), reconcileInterval)
}

// availableDelivery 限定待发、待重试且占用已到期的记录；等待分站回执的记录不在此阶段重发。
func availableDelivery(now time.Time) predicate.NoticeDelivery {
	return noticedelivery.And(
		noticedelivery.HasNoticeWith(entnotice.TypeEQ(entnotice.TypeOfficial)),
		noticedelivery.StatusIn(0, 2),
		noticedelivery.NextAttemptAtLTE(now),
		noticedelivery.Or(noticedelivery.LeaseUntilIsNil(), noticedelivery.LeaseUntilLTE(now)),
	)
}

// sendBatch 查询最多 50 条候选，逐条领取，避免一批任务未处理就先占用。
func (s *Sender) sendBatch(ctx context.Context) error {
	// 查询最多等待5秒；这里只取候选，不在查询阶段占用或更新整批投递记录。
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	rows, err := s.db.NoticeDelivery.Query().
		Where(availableDelivery(time.Now().UTC())).
		Order(ent.Asc(noticedelivery.FieldNextAttemptAt), ent.Asc(noticedelivery.FieldID)).
		Limit(50).
		WithNotice(func(query *ent.NoticeQuery) { query.Select(entnotice.FieldExpiresAt) }).
		All(queryCtx)
	cancel()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if ctx.Err() != nil || !s.client.Connected() {
			return ctx.Err()
		}
		itemCtx, stop := context.WithTimeout(ctx, 30*time.Second) // 单条处理最多30秒，结束立即释放超时资源。
		err = s.sendOne(itemCtx, row)
		stop()
		if err != nil && ctx.Err() == nil {
			logx.WithContext(ctx).Errorw("提交通知处理失败",
				logx.Field("delivery_no", row.DeliveryNo), logx.Field("error", err))
		}
	}
	return nil
}

// sendOne 用条件更新领取记录；进程中断或结果保存失败时，其他实例在占用过期后按原编号重试。
func (s *Sender) sendOne(ctx context.Context, row *ent.NoticeDelivery) error {
	now := time.Now().UTC() // 本次领取、过期判断和发送记录使用同一UTC基准时间。
	token := rand.Text()    // 随机租约标识，防止其他实例或过期请求覆盖本次处理结果。
	// 原子条件更新取得单条任务处理权；未领取成功时不向调度发送。
	if err := s.claimDelivery(ctx, row, token, now); err != nil {
		return err
	}
	data, err := s.prepare(ctx, row, now) // 查询本服务已保存的通知并组装正文，不跨RPC重新查询分站。
	if err != nil {
		if errors.Is(err, errInvalidNotice) {
			return s.finish(ctx, row, token, 4, errInvalidNotice.Error())
		}
		logx.WithContext(ctx).Errorw("读取通知内容失败",
			logx.Field("delivery_no", row.DeliveryNo), logx.Field("error", err))
		return s.retry(ctx, row, token, "读取通知内容失败，等待重试")
	}
	// 已提交但结果未知时先查调度，防止发送过期判断掩盖实际已保存的通知。
	if row.AttemptCount > 0 {
		// 通过服务WS查询node-dispatch原投递结果，先确认是否接收，再决定是否补交。
		ack, queryErr := s.client.Query(ctx, notice.ReceiptData{
			MessageID:    row.NoticeID,     // 原总站通知ID。
			DeliveryNo:   row.DeliveryNo,   // 原投递编号。
			OperatorCode: row.OperatorCode, // 原目标分站。
		})
		if unknownDispatchResult(ack, queryErr) {
			return s.retry(ctx, row, token, "调度结果暂时无法确认，等待查询")
		}
		if ack.Accepted {
			return s.waitReceipt(ctx, row, token)
		}
	}
	if data.ExpiresAt > 0 && data.ExpiresAt <= now.UnixMilli() {
		return s.finish(ctx, row, token, 5, "通知已过期，未提交调度")
	}
	// 先持久化尝试次数再写 WS；失败时不创建新投递编号。
	count, err := s.owned(row.ID, token).
		AddAttemptCount(1). // 首次提交也计数，进程中断时保留本次尝试。
		SetLastSentAt(now). // 本次开始提交的时间，不代表接收成功。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	row.AttemptCount++
	// 通过服务WS将正文提交给node-dispatch，入库应答仅表示调度受理，不等于分站保存。
	ack, err := s.client.Submit(ctx, *data)
	if err != nil {
		return s.retry(ctx, row, token, err.Error())
	}
	if !ack.Accepted {
		if !ack.Retryable {
			return s.finish(ctx, row, token, 4, ack.ErrorMessage)
		}
		return s.retry(ctx, row, token, ack.ErrorMessage)
	}
	// 调度受理后写入待回执状态，后续由confirmBatch查询最终分站保存结果。
	return s.waitReceipt(ctx, row, token)
}

// unknownDispatchResult 查询异常不代表原任务不存在，必须继续确认而非直接终止。
func unknownDispatchResult(ack dispatchws.Accepted, err error) bool {
	return err != nil || (!ack.Accepted && ack.Status != -1)
}

// claimDelivery 用条件更新领取待发送记录，避免多个实例同时提交同一投递。
func (s *Sender) claimDelivery(ctx context.Context, row *ent.NoticeDelivery, token string, now time.Time) error {
	count, err := s.db.NoticeDelivery.Update().
		Where(
			noticedelivery.IDEQ(row.ID),
			availableDelivery(now),
			noticedelivery.AttemptCountEQ(row.AttemptCount),
		).
		SetLeaseToken(token).                  // 本次领取标识，保存结果时核对。
		SetLeaseUntil(now.Add(leaseDuration)). // 进程中断后可重新领取。
		Save(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New("通知投递已被其他实例领取")
	}
	return nil
}

// waitReceipt 调度接收后十秒查询持久化结果，不因临时断线丢失最终保存回执。
func (s *Sender) waitReceipt(ctx context.Context, row *ent.NoticeDelivery, token string) error {
	_, err := s.owned(row.ID, token).
		SetStatus(1).                                        // 等待分站保存回执。
		SetAckDeadlineAt(deliveryNext(row, 10*time.Second)). // 有效期内10秒，过期待确认5分钟。
		ClearNextAttemptAt().                                // 本阶段不因缺少分站回执而再次提交调度。
		SetLastError("").                                    // 清除上次提交错误。
		ClearLeaseToken().                                   // 释放本次占用。
		ClearLeaseUntil().                                   // 与领取标识一起清空。
		Save(ctx)
	return err
}

// prepare 从已保存的通知组装投递，不重新查询分站或改变原接收范围。
func (s *Sender) prepare(ctx context.Context, row *ent.NoticeDelivery, now time.Time) (*notice.DispatchData, error) {
	// 按投递记录关联ID查询通知表，不修改通知，也不在此处执行网络发送。
	content, err := s.db.Notice.Get(ctx, row.NoticeID)
	if err != nil {
		return nil, err
	}
	if content.Type != entnotice.TypeOfficial ||
		(content.ScheduledAt != nil && content.ScheduledAt.After(now)) {
		return nil, errInvalidNotice
	}
	data := &notice.DispatchData{
		MessageID:    content.ID,                // 已保存的通知 ID。
		DeliveryNo:   row.DeliveryNo,            // 使用原编号，调度端据此去重。
		OperatorID:   row.OperatorID,            // 创建时确认的分站 ID。
		OperatorCode: row.OperatorCode,          // 创建时确认的分站编码。
		Type:         notice.Type(content.Type), // 当前只发送手动官方通知。
		SenderID:     content.SenderID,          // 创建通知的管理员。
		SentAt:       now.UnixMilli(),           // 当前这次提交时间。
	}
	if content.ExpiresAt != nil {
		data.ExpiresAt = content.ExpiresAt.UnixMilli()
	}
	if json.Unmarshal(content.Titles, &data.Titles) != nil ||
		json.Unmarshal(content.Contents, &data.Contents) != nil {
		return nil, errInvalidNotice
	}
	return data, nil
}

// owned 限制结果写入的领取身份，过期实例不得覆盖其他实例已经领取的任务。
func (s *Sender) owned(id int64, token string) *ent.NoticeDeliveryUpdate {
	return s.db.NoticeDelivery.Update().
		Where(noticedelivery.IDEQ(id), noticedelivery.LeaseTokenEQ(token),
			noticedelivery.LeaseUntilGT(time.Now().UTC()), noticedelivery.StatusIn(0, 2))
}

// retry 临时失败持续按原编号重试，间隔最多五分钟，有效期由下一次发送核对。
func (s *Sender) retry(ctx context.Context, row *ent.NoticeDelivery, token, reason string) error {
	delay := min(5*time.Second<<min(max(row.AttemptCount-1, 0), 6), 5*time.Minute) // 指数退避，最长5分钟。
	// 原子保存下次提交时间并释放租约；保留通知及原投递编号，不在内存排队。
	_, err := s.owned(row.ID, token).
		SetStatus(2).                               // 等待再次提交调度。
		SetNextAttemptAt(deliveryNext(row, delay)). // 已尝试的过期通知每5分钟核对。
		SetLastError(shortError(reason)).           // 保留通用错误原因。
		ClearLeaseToken().                          // 释放占用。
		ClearLeaseUntil().                          // 与领取标识一起清空。
		Save(ctx)
	return err
}

// finish 保存失败或过期结果；只操作投递记录，不修改通知正文或分站业务表。
func (s *Sender) finish(ctx context.Context, row *ent.NoticeDelivery, token string, state int64, reason string) error {
	_, err := s.owned(row.ID, token).
		SetStatus(state).                 // 4 提交失败或未确认，5 已过期。
		SetLastError(shortError(reason)). // 不把数据库原始错误作为通知内容发送。
		ClearNextAttemptAt().             // 停止自动提交。
		ClearLeaseToken().                // 释放占用。
		ClearLeaseUntil().                // 与领取标识一起清空。
		Save(ctx)
	return err
}

// shortError 限制错误长度，避免失败处理本身触发字段长度校验。
func shortError(value string) string {
	runes := []rune(value)
	if len(runes) > 1000 {
		return string(runes[:1000])
	}
	return value
}
