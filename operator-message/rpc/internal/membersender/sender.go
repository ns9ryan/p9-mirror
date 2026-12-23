// Package membersender 扫描已保存的会员通知，通过MQTT发布提醒，不改变正文和个人阅读状态。
package membersender

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/ent/predicate"
	"oa.98ent.com/p9/operator-message/rpc/internal/membermqtt"
)

const (
	batchSize = 50               // 每轮最多处理50条，逐条领取，不提前占用整个批次。
	leaseTime = time.Minute      // 单条最多处理40秒；崩溃后占用最多保留1分钟。
	itemTime  = 40 * time.Second // 包含查询、发布及保存结果，小于租约时长。
)

// Config 分别控制业务重试、空闲补查和批内并发。时间或次数越界会停用发送，并发越界退回串行。
type Config struct {
	Enabled       bool  `json:",optional"` // 默认关闭，开启后写接收表的提醒状态，不改变正文。
	MaxAttempts   int   `json:",optional"` // 总发布次数，含首次；默认5，允许1～100，不清零历史次数。
	RetryInterval int64 `json:",optional"` // 失败后重试间隔毫秒，默认5000，允许100～86400000。
	PollInterval  int64 `json:",optional"` // 空闲补漏间隔毫秒，默认30000，允许100～60000；正常保存立即唤醒。
	Concurrency   int   `json:",optional"` // 每批并发会员数，1～50；缺省或越界按原串行方式处理。
}

// Sender 只复用当前分站库和MQTT客户端，不创建其他服务连接。
type Sender struct {
	db      *ent.Client        // 本服务会员通知与接收关系，不能传入CRM或总站数据库。
	client  *membermqtt.Client // 已初始化客户端，连接离线不阻止后台或RPC启动。
	config  Config             // 校验后的参数副本，运行期间不动态加载YAML。
	wake    <-chan struct{}    // 仅唤醒，不保存任务及重试时间。
	running atomic.Bool        // 同一实例只运行一个发送后台。
}

// New 只校验并构造发送器，不查询数据库、不发布消息；错误交调用方降级，不终止RPC。
func New(db *ent.Client, client *membermqtt.Client, config Config, wake ...<-chan struct{}) (*Sender, error) {
	var signal <-chan struct{}
	if len(wake) > 0 {
		signal = wake[0] // 使用调用方提供的首个保存信号，未提供时仍按期限补查。
	}
	if !config.Enabled {
		return nil, nil
	}
	if db == nil || client == nil {
		return nil, errors.New("会员发送后台需要当前分站数据库及已启用的MQTT客户端")
	}
	if config.MaxAttempts == 0 {
		config.MaxAttempts = 5 // 首次也计数，达到上限后停止，不因重启恢复额度。
	}
	if config.RetryInterval == 0 {
		config.RetryInterval = 5000 // 业务发布失败后等待5秒，与连接重试分开。
	}
	if config.PollInterval == 0 {
		config.PollInterval = 30000 // 未配置时每30秒补漏；保存和连接就绪可提前唤醒。
	}
	if config.MaxAttempts < 1 || config.MaxAttempts > 100 || config.RetryInterval < 100 ||
		config.RetryInterval > 86400000 || config.PollInterval < 100 || config.PollInterval > 60000 {
		return nil, errors.New("会员发送后台的次数或毫秒间隔超出允许范围")
	}
	return &Sender{
		db:     db,     // 复用既有Ent连接，不新增数据库初始化。
		client: client, // 复用后台MQTT连接，不主动重连或新建连接。
		config: config, // 默认值仅补在副本，不修改主配置对象。
		wake:   signal, // 保存入口与后台只在本进程共用信号。
	}, nil
}

// Run 保存后唤醒、按库中期限重试；离线仍低频清理过期提醒，连接重试上限保持原配置。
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
			logx.WithContext(ctx).Errorw("处理会员提醒失败，5秒后重试", logx.Field("error", err))
			// 本轮查询失败后固定等待 5 秒，期间仅响应退出，避免连续唤醒反复查库。
			if !waitSender(ctx, 5*time.Second, nil, nil) {
				return
			}
			continue
		}
		// 每轮结束先让出 100 毫秒，再等待发送期限、保存或连接恢复信号。
		if !waitSender(ctx, 100*time.Millisecond, nil, nil) {
			return
		}
		if !waitSender(ctx, delay, s.wake, s.client.Changes()) {
			return
		}
	}
}

// dispatchRound 先处理过期，再发送到期提醒；离线不领取发布任务或消耗发送次数。
func (s *Sender) dispatchRound(ctx context.Context) (time.Duration, error) {
	if err := s.expireBatch(ctx); err != nil {
		return 0, err
	}
	if !s.client.Connected() {
		return s.reconcileInterval(), nil
	}
	if err := s.sendBatch(ctx); err != nil {
		return 0, err
	}
	return s.nextDelay(ctx)
}

// reconcileInterval 保留PollInterval字段兼容配置，用于空闲补漏，正常发送不依赖这个间隔。
func (s *Sender) reconcileInterval() time.Duration {
	return time.Duration(s.config.PollInterval) * time.Millisecond
}

// waitSender 合并通知和连接就绪信号；nil信号用于故障退避，退出会停止定时器。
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

// nextDelay 只读取最近的一条待发送关系，租约截止前不重复领取；正文有效期仍在发布前核对。
func (s *Sender) nextDelay(ctx context.Context) (time.Duration, error) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 查询下一次唤醒时间最多等待 5 秒。
	defer cancel()
	until := time.Now().UTC().Add(s.reconcileInterval()) // 只考虑下一次空闲补查前可能发送的记录。
	row, err := s.db.MemberNoticeReceiver.Query().
		Where(membernoticereceiver.StatusEQ(0), membernoticereceiver.NextAttemptAtLTE(until),
			membernoticereceiver.Or(membernoticereceiver.LeaseUntilIsNil(), membernoticereceiver.LeaseUntilLTE(until))).
		Select(membernoticereceiver.FieldID, membernoticereceiver.FieldNextAttemptAt, membernoticereceiver.FieldLeaseUntil).
		Unique(false).
		// 按重试时间和租约截止中较晚的时间排序，只取最早可处理的一条。
		Order(func(selector *sql.Selector) {
			selector.OrderExpr(sql.ExprFunc(func(b *sql.Builder) {
				b.WriteString("GREATEST(").
					Ident(selector.C(membernoticereceiver.FieldNextAttemptAt)).
					Comma().
					Ident(selector.C(membernoticereceiver.FieldLeaseUntil)).
					WriteString(") ASC NULLS FIRST")
			}))
		}).
		First(callCtx)
	if ent.IsNotFound(err) {
		return s.reconcileInterval(), nil
	}
	if err != nil {
		return 0, err
	}
	return receiverDelay(row, time.Now().UTC(), s.reconcileInterval()), nil // 查询完成后按当前 UTC 时间计算剩余等待。
}

// receiverDelay 取持久化重试与占用的较晚者；到期积压每批让步100毫秒。
func receiverDelay(row *ent.MemberNoticeReceiver, now time.Time, fallback time.Duration) time.Duration {
	next := now
	if row.NextAttemptAt.After(next) {
		next = row.NextAttemptAt
	}
	if row.LeaseUntil != nil && row.LeaseUntil.After(next) {
		next = *row.LeaseUntil
	}
	return min(max(next.Sub(now), 100*time.Millisecond), fallback)
}

// available 只领取待发送且未被占用或租约已过期的记录；个人已读和清空时间不参与修改。
func available(now time.Time) predicate.MemberNoticeReceiver {
	return membernoticereceiver.And(
		membernoticereceiver.StatusEQ(0),
		membernoticereceiver.Or(membernoticereceiver.LeaseUntilIsNil(), membernoticereceiver.LeaseUntilLTE(now)),
	)
}

// expiredNotice 仅按当前记录的分站和通知ID匹配本服务正文，不跨服务查询或误判其他分站相同ID。
func expiredNotice(now time.Time) predicate.MemberNoticeReceiver {
	return func(selector *sql.Selector) {
		table := sql.Table(membernotice.Table)
		query := sql.Select(table.C(membernotice.FieldID)).
			From(table).
			Where(sql.And(
				sql.ColumnsEQ(table.C(membernotice.FieldID), selector.C(membernoticereceiver.FieldNoticeID)),
				sql.ColumnsEQ(table.C(membernotice.FieldOperatorCode), selector.C(membernoticereceiver.FieldOperatorCode)),
				sql.LTE(table.C(membernotice.FieldExpiresAt), now),
			))
		selector.Where(sql.Exists(query))
	}
}

// expireBatch 离线时也分批停止过期提醒；条件UPDATE保证不覆盖其他实例当前租约，不删除消息。
func (s *Sender) expireBatch(ctx context.Context) error {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 一批过期处理最多5秒，不无限等待数据库。
	defer cancel()
	now := time.Now().UTC() // 当前UTC时间同时用于正文过期及租约判断。
	ids, err := s.db.MemberNoticeReceiver.Query().
		Where(available(now), expiredNotice(now)).
		Order(ent.Asc(membernoticereceiver.FieldID)).
		Limit(batchSize).
		IDs(callCtx)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = s.db.MemberNoticeReceiver.Update().
		Where(membernoticereceiver.IDIn(ids...), available(now), expiredNotice(now)).
		SetStatus(3).               // 过期停止，不再自动发布。
		SetLastError("通知已过期，停止提醒"). // 不修改正文、read_at或deleted_at。
		ClearLeaseToken().          // 仅清理未占用或已失效租约。
		ClearLeaseUntil().          // 与领取标识一起清空。
		Save(callCtx)
	return err
}

// sendBatch 只查到期候选，按会员并发，逐条条件领取；空闲时不创建发送协程。
func (s *Sender) sendBatch(ctx context.Context) error {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 本批候选查询最多等待 5 秒。
	rows, err := s.db.MemberNoticeReceiver.Query().
		Where(available(time.Now().UTC()), membernoticereceiver.NextAttemptAtLTE(time.Now().UTC())).
		Order(ent.Asc(membernoticereceiver.FieldNextAttemptAt), ent.Asc(membernoticereceiver.FieldID)).
		Limit(batchSize).
		All(queryCtx)
	cancel()
	if err != nil {
		return err
	}
	if len(rows) < 2 || s.config.Concurrency < 2 || s.config.Concurrency > batchSize {
		return s.sendRows(ctx, rows) // 兼容原有配置，单条提醒直接发送。
	}
	// 同一批内按分站和会员分组，保留各自的查询顺序；不同会员之间允许并行。
	var group errgroup.Group
	group.SetLimit(s.config.Concurrency) // 仅限制当前批次的并行队列数，空闲时不保留工作协程。
	for _, queue := range memberQueues(rows) {
		if ctx.Err() != nil || !s.client.Connected() {
			break // 不再分配新任务，等待已开始的发送退出。
		}
		group.Go(func() error {
			return s.sendRows(ctx, queue)
		})
	}
	return group.Wait() // 本批全部结束后才进入下一轮，避免叠加并发。
}

// memberQueues 按首次出现的顺序建立本批队列，批次结束后不保留任何会员数据。
func memberQueues(rows []*ent.MemberNoticeReceiver) [][]*ent.MemberNoticeReceiver {
	type recipient struct {
		operator string
		memberID int64
	}
	positions := make(map[recipient]int, len(rows))
	queues := make([][]*ent.MemberNoticeReceiver, 0, len(rows))
	for _, row := range rows {
		key := recipient{
			operator: row.OperatorCode, // 投递所属分站。
			memberID: row.MemberID,     // 该分站接收会员。
		}
		index, found := positions[key]
		if !found {
			index = len(queues)
			positions[key] = index
			queues = append(queues, nil)
		}
		queues[index] = append(queues[index], row)
	}
	return queues
}

// sendRows 按顺序处理单个队列，离线时停止领取；单条失败沿用原租约和重试策略。
func (s *Sender) sendRows(ctx context.Context, rows []*ent.MemberNoticeReceiver) error {
	for _, row := range rows {
		if ctx.Err() != nil || !s.client.Connected() {
			return ctx.Err()
		}
		itemCtx, stop := context.WithTimeout(ctx, itemTime) // 单条最多40秒，必须在1分钟租约内完成。
		err := s.sendOne(itemCtx, row)
		stop()
		if err != nil && ctx.Err() == nil {
			logx.WithContext(ctx).Errorw("发送会员提醒或保存结果失败，租约过期后继续处理",
				logx.Field("receiver_id", row.ID), logx.Field("notice_id", row.NoticeID), logx.Field("error", err))
		}
	}
	return nil
}

// sendOne 原子领取后读取原通知并发布，不开启跨网络事务；进程中断时由租约和历史次数恢复。
func (s *Sender) sendOne(ctx context.Context, row *ent.MemberNoticeReceiver) error {
	token := rand.Text()    // 每次领取独立标识，旧实例不能覆盖新实例结果。
	now := time.Now().UTC() // 本次领取的UTC时间；发布前会重新检查有效期。
	count, err := s.db.MemberNoticeReceiver.Update().
		Where(membernoticereceiver.IDEQ(row.ID), available(now),
							membernoticereceiver.NextAttemptAtLTE(now), membernoticereceiver.AttemptCountEQ(row.AttemptCount)).
		SetLeaseToken(token).              // 条件UPDATE成功才拥有发送权。
		SetLeaseUntil(now.Add(leaseTime)). // 崩溃后最多1分钟允许再次领取。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	// 领取后再次核对正文未被管理员删除；并发删除还会撤销租约并终止任务。
	content, err := s.db.MemberNotice.Query().
		Where(membernotice.IDEQ(row.NoticeID), membernotice.OperatorCodeEQ(row.OperatorCode), membernotice.DeletedAtIsNil()).
		Only(ctx)
	if ent.IsNotFound(err) {
		return s.finish(ctx, row, token, 2, "原会员通知不存在、已删除或分站不匹配")
	}
	if err != nil {
		return s.retry(ctx, row, token, "读取通知失败，稍后重试") // 未发布，不增加尝试次数。
	}
	now = time.Now().UTC() // 读取完成后再次取时，避免查询期间已过期仍发布。
	if content.ExpiresAt != nil && !content.ExpiresAt.After(now) {
		return s.finish(ctx, row, token, 3, "通知已过期，停止提醒")
	}
	if content.ScheduledAt != nil && content.ScheduledAt.After(now) {
		_, err = s.owned(row.ID, token).
			SetNextAttemptAt(*content.ScheduledAt). // 定时通知不提前发送，也不增加次数。
			ClearLeaseToken().                      // 释放给未来到期扫描。
			ClearLeaseUntil().                      // 与领取标识一起清空。
			Save(ctx)
		return err
	}
	if row.AttemptCount >= s.config.MaxAttempts {
		return s.finish(ctx, row, token, 2, "已达尝试上限，未确认结果；停止自动重试")
	}
	if !s.client.Connected() {
		return s.retry(ctx, row, token, "Broker离线，等待恢复") // 发布前离线不增加次数。
	}
	return s.publish(ctx, row, token, content.ExpiresAt)
}

// owned 只构造当前有效租约的更新器，后续Save才实际执行SQL；不影响其他记录或已终止任务。
func (s *Sender) owned(id int64, token string) *ent.MemberNoticeReceiverUpdate {
	return s.db.MemberNoticeReceiver.Update().
		Where(membernoticereceiver.IDEQ(id), membernoticereceiver.StatusEQ(0),
			membernoticereceiver.LeaseTokenEQ(token), membernoticereceiver.LeaseUntilGT(time.Now().UTC()))
}

// publish 先条件持久化尝试次数，再执行MQTT；删除撤销租约后条件更新失败，计次后的在途提醒无法撤回。
func (s *Sender) publish(ctx context.Context, row *ent.MemberNoticeReceiver, token string, expiresAt *time.Time) error {
	count, err := s.owned(row.ID, token).
		AddAttemptCount(1). // 含首次发布；崩溃后不清零，领取本身不计数。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	row.AttemptCount++ // 与已经写入数据库的次数一致，决定本次失败后是否停止。
	if expiresAt != nil && !expiresAt.After(time.Now().UTC()) {
		return s.finish(ctx, row, token, 3, "通知已过期，停止提醒") // 写次数期间也可能过期，不向Broker发布。
	}
	// 按收件记录的分站与会员发布通知 ID，只有 Broker 确认后才更新为已发送。
	if err = s.client.Publish(ctx, row.OperatorCode, row.MemberID, row.NoticeID); err != nil {
		if errors.Is(err, membermqtt.ErrNotConnected) {
			// 连接检查后、提交Paho之前断线，明确未提交；原子退还本次次数，不清零以前的尝试。
			_, err = s.owned(row.ID, token).
				AddAttemptCount(-1).                                                                              // 仅回退本次已增加的1次。
				SetNextAttemptAt(time.Now().UTC().Add(time.Duration(s.config.RetryInterval) * time.Millisecond)). // 按重试间隔推迟领取。
				SetLastError("Broker离线，等待恢复").                                                                    // 本次明确未提交。
				ClearLeaseToken().                                                                                // 释放占用等待下轮。
				ClearLeaseUntil().                                                                                // 与领取标识一起清空。
				Save(ctx)
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err() // 退出时不使用脱离生命周期的上下文写库；租约到期后按原ID恢复。
		}
		return s.retry(ctx, row, token, "MQTT发布未获确认，结果可能已到达Broker")
	}
	_, err = s.owned(row.ID, token).
		SetStatus(1).                       // 仅Broker确认，不代表会员在线、收到或已读。
		SetBrokerAckedAt(time.Now().UTC()). // 保存本服务收到确认的UTC时间。
		SetLastError("").                   // 成功清除历史失败原因。
		ClearLeaseToken().                  // 释放占用，状态1停止发送。
		ClearLeaseUntil().                  // 与领取标识一起清空。
		Save(ctx)
	return err // 确认后保存失败时，后续可能重复提醒，会员端须按notice_id去重。
}

// retry 按YAML固定间隔等待，达到总次数上限则终止；重启和连接恢复不重置已记录次数。
func (s *Sender) retry(ctx context.Context, row *ent.MemberNoticeReceiver, token, reason string) error {
	if row.AttemptCount >= s.config.MaxAttempts {
		return s.finish(ctx, row, token, 2, reason+"；已达尝试上限")
	}
	delay := time.Duration(s.config.RetryInterval) * time.Millisecond // YAML的失败等待间隔，单位毫秒。
	_, err := s.owned(row.ID, token).
		SetNextAttemptAt(time.Now().UTC().Add(delay)). // 失败完成后再等待，不提前进入下一轮。
		SetLastError(reason).                          // 仅内部固定业务提示，不保存MQTT原始错误或通知正文。
		ClearLeaseToken().                             // 状态仍为0，等待下一次扫描。
		ClearLeaseUntil().                             // 与领取标识一起清空。
		Save(ctx)
	return err
}

// finish 条件更新提醒失败或过期，终止自动发送；不删除正文、不改会员已读或清空状态。
func (s *Sender) finish(ctx context.Context, row *ent.MemberNoticeReceiver, token string, status int64, reason string) error {
	_, err := s.owned(row.ID, token).
		SetStatus(status).    // 2停止重试，3过期。
		SetLastError(reason). // 固定通用原因，不包含连接凭据。
		ClearLeaseToken().    // 终止时释放占用。
		ClearLeaseUntil().    // 与领取标识一起清空。
		Save(ctx)
	return err
}
