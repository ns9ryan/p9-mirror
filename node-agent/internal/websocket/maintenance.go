package websocket

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/core/rpc/coreclient"
	corepb "oa.98ent.com/p9/core/rpc/types/core"
	"oa.98ent.com/p9/node-agent/internal/config"
	baseclient "oa.98ent.com/p9/operator-base/rpc/client/operatorservice"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-message/rpc/client/noticeservice"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/noticepb"
)

// maintenanceWorker 只有一个执行检查后台和一个事件转发后台，事件正文仍由base持久化。
type maintenanceWorker struct {
	base        baseclient.OperatorService           // 分站维护状态与执行进度。
	conf        config.Config                        // 原服务凭据及后台开关。
	core        coreclient.Core                      // 复用原本站Core连接。
	messages    noticeservice.NoticeService          // agent原有消息转发客户端。
	wake        chan struct{}                        // 转发结束后唤醒检查，失败事件仍留在base。
	events      chan []*maintenance.MaintenanceEvent // 最多一批，不能无限堆积事件。
	forwarding  atomic.Bool                          // 同一批未结束时不重复排入相同未确认事件。
	logoutAfter atomic.Int64                         // 上次尝试踢线的事件ID，重启归零，实际进度仍取自base。
	noticeAfter atomic.Int64                         // 上次尝试发布的事件ID，独立轮转，不代表已确认。
}

// MaintenanceServices 复用agent已有连接，base管任务、Core改Salt、消息服务发提醒。
type MaintenanceServices struct {
	Base     baseclient.OperatorService
	Core     coreclient.Core
	Messages noticeservice.NoticeService
}

// StartMaintenance 不等待依赖上线；检查和转发独立，退出取消并等待后台。
func StartMaintenance(ctx context.Context, conf config.Config, clients MaintenanceServices, wake chan struct{}) func() {
	if !conf.Maintenance.Enabled {
		return func() {}
	}
	if clients.Base == nil || clients.Core == nil || len(conf.Maintenance.Secret) < 32 {
		logx.Error("维护后台缺少分站Base、Core或维护凭据，原节点连接继续运行")
		return func() {}
	}
	// 消息客户端和凭据只用于发布提醒，不阻止检查计划和撤销管理员会话。
	if clients.Messages == nil || strings.TrimSpace(conf.NoticeWS.RpcSecret) == "" {
		logx.Error("缺少分站消息客户端或通知凭据，继续执行维护踢线，待发提醒保留至配置恢复")
		clients.Messages = nil
	}
	worker := &maintenanceWorker{
		base:     clients.Base,                                  // 状态及进度持久化在分站base。
		conf:     conf,                                          // 沿用原配置，不改变连接重试或服务启动条件。
		core:     clients.Core,                                  // Core只处理管理员会话，不执行计划。
		messages: clients.Messages,                              // agent负责转发，Core内部不调用消息RPC。
		wake:     make(chan struct{}, 1),                        // 重复信号合并。
		events:   make(chan []*maintenance.MaintenanceEvent, 1), // 只保留一批在途引用。
	}
	var received <-chan struct{} = wake
	workerCtx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { worker.run(workerCtx, received) })
	workers.Go(func() { worker.forward(workerCtx) })
	return sync.OnceFunc(func() { cancel(); workers.Wait() })
}

// signalMaintenance 信号不承载唯一状态，进程崩溃仍可由base恢复计划和待转发事件。
func signalMaintenance(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// run 只调用分站base.Poll推进计划；等待时间由base返回，不被消息转发耗时阻塞。
func (w *maintenanceWorker) run(ctx context.Context, received <-chan struct{}) {
	for ctx.Err() == nil {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 单轮检查最多5秒。
		callCtx = metadata.AppendToOutgoingContext(callCtx, "x-maintenance-key", w.conf.Maintenance.Secret)
		// 仅按实际尝试推进轮询位置，转发忙时额外检查计划不会跳过尚未处理的事件。
		result, err := w.base.PollMaintenance(callCtx, &maintenance.PollMaintenanceReq{
			LogoutAfterId: w.logoutAfter.Load(), // 踢线失败或未完成页留到后续轮次。
			NoticeAfterId: w.noticeAfter.Load(), // 发布失败的提醒在同组末尾重试。
			LogoutOnly:    w.messages == nil,    // 缺消息配置仍处理所有分站的到期踢线。
		})
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logx.WithContext(ctx).Errorw("维护检查失败，5秒后重试", logx.Field("code", status.Code(err).String()))
			if !waitMaintenance(ctx, 5*time.Second, nil, nil) {
				return
			}
			continue
		}
		if len(result.GetEvents()) > 0 && w.forwarding.CompareAndSwap(false, true) {
			w.events <- result.Events // 有界通道此时为空；失败不确认，仍由base保留。
		}
		delay := maintenanceDelay(result.GetNextCheckAt(), time.Now())
		if !waitMaintenance(ctx, 100*time.Millisecond, nil, nil) {
			return
		}
		if !waitMaintenance(ctx, delay, received, w.wake) {
			return
		}
	}
}

// maintenanceDelay 缺少检查时间时保留2秒兼容；base空闲30秒，已到点批次短暂让步。
func maintenanceDelay(nextCheckAt int64, now time.Time) time.Duration {
	if nextCheckAt <= 0 {
		return 2 * time.Second
	}
	return min(max(time.UnixMilli(nextCheckAt).Sub(now), 100*time.Millisecond), 30*time.Second)
}

// waitMaintenance nil信号用于故障退避，收到重复指令也不能绕过退避持续请求Core。
func waitMaintenance(ctx context.Context, delay time.Duration, received, completed <-chan struct{}) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-received:
		return ctx.Err() == nil
	case <-completed:
		return ctx.Err() == nil
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// forward 串行转发一批并确认已接受ID；发送失败等待5秒，期间维护检查仍能正常到点执行。
func (w *maintenanceWorker) forward(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case events := <-w.events:
			err := w.forwardBatch(ctx, events)
			if err != nil && ctx.Err() == nil {
				logx.WithContext(ctx).Errorw("维护事件转发失败，保留记录重试", logx.Field("code", status.Code(err).String()))
				if !waitMaintenance(ctx, 5*time.Second, nil, nil) {
					return
				}
			}
			w.forwarding.Store(false)
			signalMaintenance(w.wake) // 成功后取下一批；失败后重新读取base校验版本和时效。
		}
	}
}

// forwardBatch 原转发和确认预算保持不变，只有消息RPC已接受的ID才能交给base确认。
func (w *maintenanceWorker) forwardBatch(ctx context.Context, events []*maintenance.MaintenanceEvent) error {
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ready := make([]*maintenance.MaintenanceEvent, 0, len(events))
	var rotationErr error
	rotationCtx, stopRotation := context.WithTimeout(callCtx, 14*time.Second) // 为发布和确认预留6秒。
	defer stopRotation()
	for _, event := range events {
		if !event.LogoutCompleted {
			if rotationCtx.Err() != nil {
				rotationErr = rotationCtx.Err()
				continue
			}
			w.logoutAfter.Store(event.Id) // 尝试失败也让下一站先执行，不改变数据库分页进度。
			done, err := w.rotatePage(rotationCtx, event)
			if err != nil {
				rotationErr = err
				continue
			} // 失败任务保留，但不阻塞已完成事件。
			if !done {
				continue
			}
		}
		ready = append(ready, event)
	}
	// 没有消息客户端时不调用发布或确认，已完成踢线的事件保留在base。
	if w.messages == nil {
		return rotationErr
	}
	ids, forwardErr := w.forwardMaintenance(callCtx, ready)
	if len(ids) == 0 {
		if forwardErr != nil {
			return forwardErr
		}
		return rotationErr
	}
	ackCtx, stop := context.WithTimeout(callCtx, 3*time.Second)
	defer stop()
	ackCtx = metadata.AppendToOutgoingContext(ackCtx, "x-maintenance-key", w.conf.Maintenance.Secret)
	_, err := w.base.AcknowledgeMaintenance(ackCtx, &maintenance.AcknowledgeMaintenanceReq{Ids: ids}) // 只确认已接受事件。
	if err != nil {
		return err
	}
	if forwardErr != nil {
		return forwardErr
	}
	return rotationErr
}

// forwardMaintenance 每轮转发最多10秒，短截止时间最多用剩余时间的四分之三，避免确认阶段饿死。
func (w *maintenanceWorker) forwardMaintenance(ctx context.Context, events []*maintenance.MaintenanceEvent) ([]int64, error) {
	budget := 10 * time.Second // 预留本轮20秒中的查询和确认时间，不改变后台启动方式。
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, max(time.Until(deadline)*3/4, 0)) // 调用方期限更短时同样保留确认余量。
	}
	forwardCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	ids := make([]int64, 0, len(events)) // 只收集已经被opmess接受发布的事件编号。
	var forwardErr error
	for _, event := range events {
		if forwardCtx.Err() != nil {
			return ids, forwardCtx.Err()
		}
		publishCtx, stop := context.WithTimeout(forwardCtx, 2*time.Second) // 单条转发2秒，失败保留事件供重试。
		publishCtx = metadata.AppendToOutgoingContext(publishCtx, "x-notice-service-key", w.conf.NoticeWS.RpcSecret)
		w.noticeAfter.Store(event.GetId()) // 失败也轮转，只有消息服务受理后才加入确认列表。
		_, publishErr := w.messages.PublishMaintenance(publishCtx, &noticepb.MaintenanceEventRequest{
			EventId:      event.GetId(),           // base已经提交的事件主键，供重复提醒去重。
			OperatorCode: event.GetOperatorCode(), // 只提醒对应分站的管理员连接。
			Revision:     event.GetRevision(),     // 当前维护版本，前端过滤旧版本提醒。
			Kind:         event.GetKind(),         // 提前、开始、结束或单独踢线事件。
			StartsAt:     event.GetStartsAt(),     // 关联计划的开始Unix毫秒。
			EndsAt:       event.GetEndsAt(),       // 关联计划的结束Unix毫秒。
		})
		stop()
		if publishErr != nil {
			forwardErr = publishErr
			continue
		}
		ids = append(ids, event.GetId()) // 只收集消息RPC已接受的事件，后面回base确认。
	}
	return ids, forwardErr
}

// rotatePage 先保存本页原会话摘要，再一次RPC批量改盐；重启或结果未知仍重试原页。
func (w *maintenanceWorker) rotatePage(ctx context.Context, event *maintenance.MaintenanceEvent) (bool, error) {
	ctx = metadata.AppendToOutgoingContext(ctx, "x-maintenance-key", w.conf.Maintenance.Secret)
	if !event.RotationReady {
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second) // 获取本页最多200人。
		versions, err := w.core.SessionVersions(callCtx, &corepb.SessionVersionsReq{
			OperatorCode: event.OperatorCode,   // 事件目标分站。
			EventId:      event.Id,             // Core只接受仍有效的任务。
			AfterUserId:  event.RotationCursor, // 从持久化游标接着处理。
		})
		cancel()
		if err != nil {
			return false, err
		}
		users := make([]*maintenance.MaintenanceSession, 0, len(versions.Users))
		for _, user := range versions.Users {
			users = append(users, &maintenance.MaintenanceSession{
				UserId:   user.UserId,   // 本页目标管理员。
				SaltHash: user.SaltHash, // 只持久化摘要，不保存Salt。
			})
		}
		callCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
		prepared, err := w.base.PrepareMaintenanceRotation(callCtx, &maintenance.PrepareMaintenanceRotationReq{
			EventId: event.Id,             // 维护事件编号。
			Cursor:  event.RotationCursor, // 条件匹配原进度。
			Users:   users,                // 写库成功前绝不调用Salt修改。
		})
		cancel()
		if err != nil {
			return false, err
		}
		event = prepared // 并发或重试时使用base首次保存的摘要页。
	}
	processed, err := w.revokePage(ctx, event) // 一次RPC处理本页，失败不推进base游标。
	if err != nil {
		return false, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = w.base.CompleteMaintenanceRotation(callCtx, &maintenance.CompleteMaintenanceRotationReq{
		EventId:        event.Id,             // 只确认本页已处理。
		Cursor:         event.RotationCursor, // 旧游标不允许推进新页。
		ProcessedCount: processed,            // 整页改盐已提交；0兼容空末页确认。
	})
	if err != nil {
		return false, err
	}
	return event.RotationLastPage && int(processed) == len(event.RotationUsers), nil // 全部末页完成才发送退出提醒。
}

// revokePage 批量交给Core核对并改盐；提交结果未知时不确认进度，原快照重试不会二次改盐。
func (w *maintenanceWorker) revokePage(ctx context.Context, event *maintenance.MaintenanceEvent) (int32, error) {
	if len(event.RotationUsers) == 0 {
		return 0, nil // 空末页不调用Core，但仍需交base确认整个任务完成。
	}
	budget := 3 * time.Second // 单次批量RPC最多3秒，原轮次总预算不变。
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-3*time.Second) // 为保存base进度预留3秒。
	}
	if budget <= 0 {
		return 0, context.DeadlineExceeded // 未开始改盐，保留原页等下轮处理。
	}
	users := make([]*corepb.UserSessionVersion, 0, len(event.RotationUsers))
	for _, item := range event.RotationUsers {
		users = append(users, &corepb.UserSessionVersion{
			UserId:   item.GetUserId(),   // 原持久化快照的管理员ID，不能重新扩大目标范围。
			SaltHash: item.GetSaltHash(), // 始终使用base首次保存的旧盐摘要。
		})
	}
	callCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result, err := w.core.RevokeUserSessions(callCtx, &corepb.RevokeUserSessionsReq{
		OperatorCode: event.OperatorCode, // Core同时检查当前分站和维护任务有效性。
		EventId:      event.Id,           // 已取消、已改期或已完成的任务不能继续修改。
		Users:        users,              // 整页一次提交，每人仍使用独立新盐。
	})
	if err != nil {
		return 0, err // 不推进游标；Core已提交但回执丢失时也重试相同摘要。
	}
	if result.GetProcessedCount() != int32(len(users)) || result.GetChangedCount() < 0 ||
		result.GetChangedCount() > result.GetProcessedCount() {
		return 0, status.Error(codes.Internal, "Core返回的批量会话处理人数无效")
	}
	return result.ProcessedCount, nil // 只按完整成功的页确认base进度。
}
