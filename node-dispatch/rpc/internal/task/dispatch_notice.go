package task

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/node"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/noticetask"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/operatornode"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/predicate"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/noticeconnection"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"

	"github.com/zeromicro/go-zero/core/logx"
)

// NoticeDispatchConfig 控制通知后台；默认关闭，关闭时仍接收并保存通知。
type NoticeDispatchConfig struct {
	Enabled bool `json:",optional"` // true 开启下发，失败只记录日志，不退出原 RPC。
}

const (
	noticeReconcileInterval = 30 * time.Second       // 空闲时低频补漏，不作为新任务的正常发送入口。
	noticeBatchPause        = 100 * time.Millisecond // 批次间短暂让步，避免积压或重复信号连续查库。
	noticeErrorBackoff      = 5 * time.Second        // 查询失败后至少等待5秒，唤醒不能跳过故障退避。
	noticeOfflineReason     = "分站通知连接离线"
)

// WakeNotices 只合并本实例的检查信号，任务正文、状态和重试时间始终以数据库为准。
func (s *Service) WakeNotices() {
	select {
	case s.noticeWake <- struct{}{}:
	default: // 已有待处理信号时合并，不阻塞保存请求或堆积后台。
	}
}

// RunNotices 恢复已保存任务；新任务立即唤醒，重试按数据库时间等待，空闲30秒补漏。
func (s *Service) RunNotices(ctx context.Context, connections *noticeconnection.Manager) {
	if !s.noticeRunning.CompareAndSwap(false, true) {
		return // 同一实例重复调用不启动第二个发送后台。
	}
	defer s.noticeRunning.Store(false)
	for ctx.Err() == nil {
		// 首轮直接读取持久化任务，恢复重启前的重试和已经失效的占用。
		if err := s.dispatchNoticeBatch(ctx, connections); err != nil {
			if !s.noticeQueryFailed(ctx, err) {
				return
			}
			continue
		}
		delay, err := s.nextNoticeDelay(ctx) // 同时考虑下次重试时间和其他实例的占用期限。
		if err != nil {
			if !s.noticeQueryFailed(ctx, err) {
				return
			}
			continue
		}
		if !waitNotices(ctx, noticeBatchPause, nil) {
			return
		}
		if !waitNotices(ctx, delay, s.noticeWake) {
			return
		}
	}
}

// noticeQueryFailed 查询故障不退出服务；等待期间重复信号合并，避免故障时高频重试。
func (s *Service) noticeQueryFailed(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	logx.WithContext(ctx).Errorw("读取通知分发任务失败，5秒后重试", logx.Field("error", err))
	return waitNotices(ctx, noticeErrorBackoff, nil)
}

// waitNotices 等待事件或期限；nil信号只等待定时，退出会停止定时器，不留下后台任务。
func waitNotices(ctx context.Context, delay time.Duration, wake <-chan struct{}) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return ctx.Err() == nil
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// nextNoticeDelay 只读取最近可处理的一条任务；不加载全部任务或重置数据库中的重试时间。
func (s *Service) nextNoticeDelay(ctx context.Context) (time.Duration, error) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 调度时间查询最多5秒，不阻塞服务监听。
	defer cancel()
	now := time.Now().UTC() // 用当前UTC时刻确定本次30秒检查窗口。
	until := now.Add(noticeReconcileInterval)
	row, err := s.db.NoticeTask.Query().
		Where(
			noticetask.StatusIn(0, 1, 2),
			noticetask.Or(noticetask.NextAttemptAtLTE(until),
				noticetask.And(noticetask.StatusEQ(1), noticetask.NextAttemptAtIsNil())),
			noticetask.Or(noticetask.LeaseUntilIsNil(), noticetask.LeaseUntilLTE(until)),
		).
		Select(noticetask.FieldID, noticetask.FieldNextAttemptAt, noticetask.FieldLeaseUntil).
		Unique(false). // 单表无重复，允许按未选中的组合时间表达式排序。
		Order(func(selector *sql.Selector) {
			// PostgreSQL取重试和占用的较晚时间；旧回执任务两者为空时优先处理。
			selector.OrderExpr(sql.ExprFunc(func(builder *sql.Builder) {
				builder.WriteString("GREATEST(").
					Ident(selector.C(noticetask.FieldNextAttemptAt)).
					Comma().
					Ident(selector.C(noticetask.FieldLeaseUntil)).
					WriteString(") ASC NULLS FIRST")
			}))
		}).
		First(callCtx)
	if ent.IsNotFound(err) {
		return noticeReconcileInterval, nil
	}
	if err != nil {
		return 0, err
	}
	return noticeTaskDelay(row, time.Now().UTC()), nil // 扣除查询耗时，避免额外推迟已到期重试。
}

// noticeTaskDelay 不早于重试时间或占用截止；到期积压每批短暂让步，最长30秒核对一次。
func noticeTaskDelay(row *ent.NoticeTask, now time.Time) time.Duration {
	next := now
	if row.NextAttemptAt != nil && row.NextAttemptAt.After(next) {
		next = *row.NextAttemptAt
	}
	if row.LeaseUntil != nil && row.LeaseUntil.After(next) {
		next = *row.LeaseUntil
	}
	return min(max(next.Sub(now), noticeBatchPause), noticeReconcileInterval)
}

// ResumeNotices 连接恢复时只提前重试该节点的离线任务，不跳过保存失败退避或回执等待。
func (s *Service) ResumeNotices(ctx context.Context, nodeCode string) error {
	defer s.WakeNotices() // 查询失败仍提醒正常后台检查，连接继续运行。
	codes, err := s.db.OperatorNode.Query().
		Where(operatornode.HasNodeWith(node.CodeEQ(nodeCode), node.StatusEQ(1))).
		Select(operatornode.FieldOperatorCode).
		Strings(ctx)
	if err != nil || len(codes) == 0 {
		return err
	}
	now := time.Now().UTC() // 只提前尚未过期且占用已释放的离线任务。
	return s.db.NoticeTask.Update().
		Where(
			noticetask.OperatorCodeIn(codes...),
			noticetask.StatusEQ(2),
			noticetask.LastErrorEQ(noticeOfflineReason),
			noticetask.NextAttemptAtNotNil(),
			noticetask.Or(noticetask.ExpiresAtIsNil(), noticetask.ExpiresAtGT(now)),
			noticetask.Or(noticetask.LeaseUntilIsNil(), noticetask.LeaseUntilLTE(now)),
		).
		SetNextAttemptAt(now). // 只改变检查时间，原投递编号和尝试次数保持不变。
		Exec(ctx)
}

// dueNotice 领取待发、待重试及回执超时任务；旧状态1没有截止时间时也允许补发。
func dueNotice(now time.Time) predicate.NoticeTask {
	return noticetask.And(
		noticetask.StatusIn(0, 1, 2),
		noticetask.Or(noticetask.NextAttemptAtLTE(now),
			noticetask.And(noticetask.StatusEQ(1), noticetask.NextAttemptAtIsNil())),
		noticetask.Or(noticetask.LeaseUntilIsNil(), noticetask.LeaseUntilLTE(now)),
	)
}

// dispatchNoticeBatch 查询受5秒超时限制；逐条处理，每条最多10秒，不提前占用整批记录。
func (s *Service) dispatchNoticeBatch(ctx context.Context, connections *noticeconnection.Manager) error {
	// 从notice_task读取最多50条到期候选；本次查询不占用记录，也不改原运维任务。
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	rows, err := s.db.NoticeTask.Query().
		Where(dueNotice(time.Now().UTC())).
		Order(ent.Asc(noticetask.FieldNextAttemptAt), ent.Asc(noticetask.FieldID)).
		Limit(50).
		All(queryCtx)
	cancel()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		itemCtx, stop := context.WithTimeout(ctx, 10*time.Second) // 每条任务最多处理10秒，避免阻塞后续通知。
		err = s.dispatchNotice(itemCtx, connections, row)
		stop()
		if err != nil && ctx.Err() == nil {
			logx.WithContext(ctx).Errorw("更新通知下发结果失败",
				logx.Field("delivery_no", row.DeliveryNo), logx.Field("error", err))
		}
	}
	return nil
}

// dispatchNotice 条件领取防止多实例同时发送；进程中断或结果保存失败时最多占用1分钟。
func (s *Service) dispatchNotice(ctx context.Context, connections *noticeconnection.Manager, row *ent.NoticeTask) error {
	now := time.Now().UTC() // 当前UTC时间用于到期、有效期和租约判断。
	token := rand.Text()    // 本次领取标识，只有持有此有效租约的处理者才能更新结果。
	// 原子条件UPDATE领取任务，不跨网络持有数据库事务；未领取成功不继续下发。
	count, err := s.db.NoticeTask.Update().
		Where(noticetask.IDEQ(row.ID), dueNotice(now), noticetask.AttemptCountEQ(row.AttemptCount)).
		SetLeaseToken(token).                // 本次领取身份，更新结果时须匹配。
		SetLeaseUntil(now.Add(time.Minute)). // 超过占用时间才允许其他实例重新领取。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	if row.AttemptCount == 0 && row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
		return s.finishNotice(ctx, row.ID, token, 5, "通知已过期，停止下发")
	}
	// 重新解码已保存快照并核对任务身份，发现快照损坏时终止当前任务。
	var data protocol.NoticeSubmitData
	if json.Unmarshal(row.Payload, &data) != nil || validateNotice(data) != nil ||
		data.OperatorCode != row.OperatorCode || data.MessageID != row.MessageID || data.DeliveryNo != row.DeliveryNo {
		return s.finishNotice(ctx, row.ID, token, 4, "已保存的通知内容与任务不匹配")
	}
	// 读取现有分站节点关系，不维护通知分站名单，也不调用其他RPC。
	target, err := s.noticeNode(ctx, row.OperatorCode)
	if ent.IsNotFound(err) {
		return s.retryNotice(ctx, row, token, "分站未绑定启用的节点", 5*time.Second)
	}
	if err != nil {
		return err
	}
	return s.writeNotice(ctx, connections, row, token, target.Code) // 找到归属节点后使用其独立通知WS下发。
}

// writeNotice 先保存下发编号、目标节点及回执截止时间，防止快速回执被后续写入覆盖。
func (s *Service) writeNotice(ctx context.Context, connections *noticeconnection.Manager, row *ent.NoticeTask, token, nodeCode string) error {
	attemptID := rand.Text()                                            // 每次实际下发生成独立编号，回执必须匹配最近一次尝试。
	next, reason := noticeRetry(row.ExpiresAt, time.Minute, "等待分站保存回执") // 过期后只低频核对原保存结果。
	// 调用通知连接管理器；回调先将下发身份和超时写库，回调成功后才写WS。
	err := connections.SendNotice(ctx, noticeconnection.Delivery{
		NodeCode:  nodeCode,    // 现有关系查到的接收节点。
		AttemptID: attemptID,   // 当前下发编号。
		Payload:   row.Payload, // 原正文快照。
	}, func(instanceID string) error {
		count, saveErr := s.ownedNotice(row.ID, token).
			SetStatus(1).                    // 先等待回执，随后才执行网络写入。
			AddAttemptCount(1).              // 实际下发尝试计数，重启不会归零。
			SetAttemptID(attemptID).         // 拒绝旧尝试回执。
			SetInstanceID(instanceID).       // 复用下发身份字段保存选定节点编码。
			SetLastSentAt(time.Now().UTC()). // 写入开始时间。
			SetNextAttemptAt(next).          // 正常1分钟，过期待确认5分钟。
			SetLastError(reason).            // 不把WS成功当作保存成功。
			Save(ctx)
		if saveErr != nil {
			return saveErr
		}
		if count == 0 {
			return errors.New("通知任务领取已失效")
		}
		row.AttemptCount++
		return nil
	})
	if err != nil {
		reason := "写入分站通知连接失败，接收结果未知"
		if errors.Is(err, noticeconnection.ErrNoticeOffline) {
			reason = noticeOfflineReason
		}
		delay := 5 * time.Second << min(max(row.AttemptCount-1, 0), 6) // 按实际尝试次数退避，后续限制到5分钟。
		return s.retryNotice(ctx, row, token, reason, delay)
	}
	// 只释放仍由本次领取持有的记录；回执已更新状态时不覆盖其结果。
	return s.ownedNotice(row.ID, token).
		ClearLeaseToken(). // 网络写入完成，释放占用。
		ClearLeaseUntil(). // 保留回执超时重试时间。
		Exec(ctx)
}

// ownedNotice 过期进程不能更新其他实例已领取的任务。
func (s *Service) ownedNotice(id int64, token string) *ent.NoticeTaskUpdate {
	return s.db.NoticeTask.Update().
		Where(noticetask.IDEQ(id), noticetask.LeaseTokenEQ(token),
			noticetask.LeaseUntilGT(time.Now().UTC()), noticetask.StatusIn(0, 1, 2))
}

// retryNotice 离线等待不累计次数；临时失败持续补发，退避间隔最多五分钟。
func (s *Service) retryNotice(ctx context.Context, row *ent.NoticeTask, token, reason string, delay time.Duration) error {
	next, reason := noticeRetry(row.ExpiresAt, delay, reason) // 已尝试任务过期后保留待确认，不持续高频扫描。
	_, err := s.ownedNotice(row.ID, token).
		SetStatus(2).                       // 等待连接恢复或下一次重试。
		SetNextAttemptAt(next).             // 过期待确认固定5分钟，其他失败仍按原退避。
		SetLastError(noticeReason(reason)). // 只保存通用错误原因。
		ClearLeaseToken().                  // 释放占用。
		ClearLeaseUntil().                  // 允许下一次领取。
		Save(ctx)
	return err
}

// finishNotice 保存不可重试失败或首次下发前已过期结果，不伪造分站成功回执。
func (s *Service) finishNotice(ctx context.Context, id int64, token string, state int64, reason string) error {
	_, err := s.ownedNotice(id, token).
		SetStatus(state).                   // 不把网络写入当作分站保存成功。
		SetLastError(noticeReason(reason)). // 保存永久失败或过期原因，按字符限制长度。
		ClearNextAttemptAt().               // 仅终止当前不可投递任务。
		ClearLeaseToken().                  // 释放占用。
		ClearLeaseUntil().                  // 与占用标识一起清空。
		Save(ctx)
	return err
}

// noticeReason 按字符截断通用错误，避免多字节内容被切断。
func noticeReason(reason string) string {
	if utf8.RuneCountInString(reason) > 1000 {
		return string([]rune(reason)[:1000])
	}
	return reason
}
