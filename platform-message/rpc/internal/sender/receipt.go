package sender

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	entnotice "oa.98ent.com/p9/platform-message/rpc/ent/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent/noticedelivery"
	"oa.98ent.com/p9/platform-message/rpc/internal/dispatchws"
)

// confirmBatch 每轮最多核对50条待回执记录；并发实例通过租约领取，不重新发送正文。
func (s *Sender) confirmBatch(ctx context.Context) error {
	// 只查已到回执查询时间且未被其他实例占用的记录，查询本身不领取任务。
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	rows, err := s.db.NoticeDelivery.Query().
		Where(noticedelivery.StatusEQ(1), noticedelivery.AckDeadlineAtLTE(time.Now().UTC()),
			noticedelivery.Or(noticedelivery.LeaseUntilIsNil(), noticedelivery.LeaseUntilLTE(time.Now().UTC()))).
		Order(ent.Asc(noticedelivery.FieldAckDeadlineAt), ent.Asc(noticedelivery.FieldID)).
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
		itemCtx, stop := context.WithTimeout(ctx, 20*time.Second)
		err = s.confirmOne(itemCtx, row)
		stop()
		if err != nil {
			logx.WithContext(ctx).Errorw("查询分站保存回执失败，稍后重试",
				logx.Field("delivery_no", row.DeliveryNo), logx.Field("error", err))
		}
	}
	return nil
}

// confirmOne 查询失败保留待回执；成功只使用调度已持久化的分站首次保存时间。
func (s *Sender) confirmOne(ctx context.Context, row *ent.NoticeDelivery) error {
	token := rand.Text()    // 本次回执查询的独立租约标识。
	now := time.Now().UTC() // 用于判断回执查询是否到期及租约是否过期。
	// 条件更新领取单条记录；这是原子UPDATE，不是跨服务数据库事务。
	count, err := s.db.NoticeDelivery.Update().
		Where(
			noticedelivery.IDEQ(row.ID),
			noticedelivery.StatusEQ(1),
			noticedelivery.AckDeadlineAtLTE(now),
			noticedelivery.Or(noticedelivery.LeaseUntilIsNil(), noticedelivery.LeaseUntilLTE(now)),
		).
		SetLeaseToken(token).                // 本次确认身份。
		SetLeaseUntil(now.Add(time.Minute)). // 中断后允许其他实例继续查询。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	// 调用服务WS客户端查询node-dispatch持久化结果，不直接访问分站数据库。
	ack, queryErr := s.client.Query(ctx, notice.ReceiptData{
		MessageID:    row.NoticeID,     // 原总站通知ID。
		DeliveryNo:   row.DeliveryNo,   // 原投递编号。
		OperatorCode: row.OperatorCode, // 原目标分站。
	})
	// 这里只构造结果UPDATE；下方Exec才实际写库，且只允许当前有效租约更新。
	update := s.db.NoticeDelivery.Update().
		Where(
			noticedelivery.IDEQ(row.ID),
			noticedelivery.StatusEQ(1),
			noticedelivery.LeaseTokenEQ(token),
			noticedelivery.LeaseUntilGT(time.Now().UTC()),
		).
		ClearLeaseToken(). // 每次确认后释放占用。
		ClearLeaseUntil()  // 查询失败也不占用下一轮。
	if queryErr != nil || (!ack.Accepted && ack.Status != -1) {
		return update.
			SetAckDeadlineAt(deliveryNext(row, 30*time.Second)). // 调度不可达不推断丢失，过期后每5分钟核对。
			SetLastError("暂时无法确认分站保存结果，等待查询").                   // 保留待回执状态。
			Exec(ctx)
	}
	return saveReceipt(ctx, update, ack, deliveryNext(row, 10*time.Second)) // 保存调度结果，过期待确认降低频率。
}

// saveReceipt 成功、永久失败、过期分别保存；调度不存在时按原编号补交，不创建新通知。
func saveReceipt(ctx context.Context, update *ent.NoticeDeliveryUpdate, ack dispatchws.Accepted, next time.Time) error {
	if ack.Accepted && ack.Status == 3 {
		if ack.ReceivedAt <= 0 || ack.ReceivedAt > time.Now().Add(time.Minute).UnixMilli() {
			return errors.New("调度返回的首次保存时间无效")
		}
		return update.
			SetStatus(3).                                        // 分站确认已保存，不代表账号已读。
			SetReceivedAt(time.UnixMilli(ack.ReceivedAt).UTC()). // 分站首次保存时间。
			SetConfirmedAt(time.Now().UTC()).                    // 总站首次确认时间。
			SetLastError("").                                    // 成功清除历史错误。
			ClearAckDeadlineAt().                                // 不再等待回执。
			ClearNextAttemptAt().                                // 不再发送。
			Exec(ctx)
	}
	if ack.Accepted && (ack.Status == 4 || ack.Status == 5) {
		return update.
			SetStatus(ack.Status).                      // 永久失败或过期。
			SetLastError(shortError(ack.ErrorMessage)). // 调度过滤后的业务原因。
			ClearAckDeadlineAt().                       // 停止结果查询。
			ClearNextAttemptAt().                       // 停止自动投递。
			Exec(ctx)
	}
	if !ack.Accepted && ack.Status == -1 {
		return update.
			SetStatus(2).                    // 原调度任务确实不存在。
			SetNextAttemptAt(next).          // 使用原编号补交，过期后降低频率。
			ClearAckDeadlineAt().            // 恢复提交阶段。
			SetLastError("调度未找到原任务，按原编号补交"). // 不直接宣告分站失败。
			Exec(ctx)
	}
	return update.
		SetAckDeadlineAt(next).                     // 调度仍在等待分站，过期后5分钟再确认。
		SetLastError(shortError(ack.ErrorMessage)). // 可见当前离线或临时故障原因。
		Exec(ctx)
}
