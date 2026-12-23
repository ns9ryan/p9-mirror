package svc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-dispatch/rpc/pb/nodedispatchrpc/dispatchpb"
	"oa.98ent.com/p9/platform-operator/pkg/maintenance"
	"oa.98ent.com/p9/platform-operator/rpc/ent"
	"oa.98ent.com/p9/platform-operator/rpc/ent/maintenancedelivery"
	"oa.98ent.com/p9/platform-operator/rpc/internal/dispatchws"
)

// WakeMaintenance 只合并本进程唤醒；数据库任务和下次尝试时间是恢复依据。
func (s *ServiceContext) WakeMaintenance() {
	select {
	case s.MaintenanceWake <- struct{}{}:
	default:
	}
}

// StartMaintenance 按配置启动独立发送后台；WS故障不影响原RPC监听。
func (s *ServiceContext) StartMaintenance() func() {
	if !s.Config.MaintenanceDispatch.Enabled {
		return func() {}
	}
	if s.DispatchWS == nil {
		logx.Error("维护下发未启用：DispatchWS不可用，原RPC继续运行")
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if err := s.dispatchMaintenance(ctx); err != nil && ctx.Err() == nil {
				logx.Errorw("维护任务下发失败，保留任务重试", logx.Field("error", err))
			}
			timer := time.NewTimer(5 * time.Second) // 活跃任务每5秒核对；空闲仅30秒补漏。
			if !s.hasMaintenanceWork(ctx) {
				timer.Reset(30 * time.Second)
			}
			select {
			case <-ctx.Done():
			case <-s.MaintenanceWake:
			case <-timer.C:
			}
			timer.Stop()
		}
	}()
	return func() { cancel(); <-done }
}

// hasMaintenanceWork 只判断是否还有待发任务，不修改计划或通知。
func (s *ServiceContext) hasMaintenanceWork(ctx context.Context) bool {
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	exists, err := s.DB.MaintenanceDelivery.Query().
		Where(maintenancedelivery.StatusIn(0, 1, 2)).
		Exist(callCtx)
	return err != nil || exists
}

// dispatchMaintenance 有界领取到期任务；租约过期后其他实例可接管，网络不放在事务内。
func (s *ServiceContext) dispatchMaintenance(ctx context.Context) error {
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	now := time.Now().UTC() // 到期查询及租约使用同一UTC时刻。
	rows, err := s.DB.MaintenanceDelivery.Query().
		Where(maintenancedelivery.StatusIn(0, 1, 2), maintenancedelivery.NextAttemptAtLTE(now),
			maintenancedelivery.Or(maintenancedelivery.LeaseUntilIsNil(), maintenancedelivery.LeaseUntilLTE(now))).
		Order(ent.Asc(maintenancedelivery.FieldNextAttemptAt), ent.Asc(maintenancedelivery.FieldID)).
		Limit(20).
		All(callCtx)
	cancel()
	if err != nil {
		return err
	}
	var failures error
	for _, row := range rows {
		if ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		if err = s.dispatchMaintenanceOne(ctx, row); err != nil {
			// 每条独立领取和落库；一条失败不能阻塞同批其他分站。
			failures = errors.Join(failures, fmt.Errorf("维护投递%d失败: %w", row.ID, err))
		}
	}
	return failures
}

// dispatchMaintenanceOne 条件领取后使用原task_submit；结果未知时保留同一调度请求编号。
func (s *ServiceContext) dispatchMaintenanceOne(ctx context.Context, row *ent.MaintenanceDelivery) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second) // 包含数据库和最多10秒的WS等待，短于领取租约。
	defer cancel()
	token := uuid.NewString()
	now := time.Now().UTC() // 本次领取标识和租约绑定，过期后允许其他实例恢复。
	count, err := s.DB.MaintenanceDelivery.Update().
		Where(maintenancedelivery.IDEQ(row.ID), maintenancedelivery.StatusIn(0, 1, 2),
								maintenancedelivery.NextAttemptAtLTE(now),
								maintenancedelivery.Or(maintenancedelivery.LeaseUntilIsNil(), maintenancedelivery.LeaseUntilLTE(now))).
		SetLeaseToken(token).                     // 当前实例领取标识，后续结果仍须匹配。
		SetLeaseUntil(now.Add(30 * time.Second)). // 崩溃后可重新领取。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	// 历史投递也按当前节点连接上限检查，避免重试时发出超限消息。
	params, err := MaintenanceTaskParams(row)
	if err != nil {
		reason := "维护指令内容损坏，停止本次投递"
		if status.Code(err) == codes.InvalidArgument {
			reason = status.Convert(err).Message()
		}
		// 损坏或超限的快照重试也无法恢复，标记终止并释放本次租约。
		return s.DB.MaintenanceDelivery.Update().
			Where(maintenancedelivery.IDEQ(row.ID), maintenancedelivery.LeaseTokenEQ(token)).
			SetStatus(4).         // 本条永久失败，不影响其他投递。
			SetLastError(reason). // 只保存失败原因，不记录文案。
			ClearLeaseUntil().
			SetLeaseToken("").
			Exec(ctx)
	}
	result, sendErr := s.DispatchWS.SubmitMaintenance(ctx, &dispatchpb.SubmitTaskRequest{
		RequestNo: fmt.Sprintf("maintenance-%s-%d", row.DeliveryNo, row.AttemptCount), // 调度去重编号。
		Target:    "operator-base",                                                    // 固定为分站维护执行服务。
		TaskType:  "APPLY_OPERATOR_MAINTENANCE",                                       // 独立维护任务，di核实分站对应节点。
		Params:    string(params),                                                     // 同一次业务重试保持原指令。
	})
	return s.saveMaintenanceDelivery(ctx, row.ID, token, result, sendErr)
}

// saveMaintenanceDelivery 只提交本实例租约对应的结果，超时仍保留原编号核对，不重复保存计划。
func (s *ServiceContext) saveMaintenanceDelivery(ctx context.Context, id int64, token string, result *dispatchws.MaintenanceResult, sendErr error) error {
	update := s.DB.MaintenanceDelivery.Update().
		Where(maintenancedelivery.IDEQ(id), maintenancedelivery.LeaseTokenEQ(token)).
		ClearLeaseUntil(). // 本次结束释放租约，失败仍留到期任务。
		SetLeaseToken("").
		SetNextAttemptAt(time.Now().UTC().Add(5 * time.Second)) // 业务核对间隔，与WS连接重试分开。
	if sendErr != nil {
		update.SetStatus(2).
			SetLastError("调度连接或回复暂不可用")
	} else {
		update.SetTaskNo(result.TaskNo).
			SetLastError("")
		switch {
		case result.Code == 3 || result.Code == 6 || result.Code == 7 || result.Code == 16:
			update.SetStatus(4).
				SetLastError("维护任务参数或服务权限无效，停止本次投递")
		case result.Code != 0:
			update.SetStatus(2).
				SetLastError("调度暂未受理维护任务")
		case result.Status == 3 && result.SavedAt > 0:
			update.SetStatus(3).
				SetReceivedAt(time.UnixMilli(result.SavedAt))
		case result.Status == 4 || result.Stale:
			update.SetStatus(2).
				AddAttemptCount(1).
				SetLastError("维护任务执行失败或超时，准备下一次下发")
		default:
			update.SetStatus(1) // 已受理，后续同编号核对持久化结果。
		}
	}
	if err := update.Exec(ctx); err != nil {
		return err
	}
	return sendErr
}

// MaintenanceTaskParams 按投递快照编码参数，保存和重试都校验发往 Agent 的整条消息。
func MaintenanceTaskParams(row *ent.MaintenanceDelivery) ([]byte, error) {
	var command maintenance.OperatorMaintenanceCommand
	if err := json.Unmarshal(row.Payload, &command); err != nil {
		return nil, err
	}
	fields := map[string]any{
		"delivery_no":   row.DeliveryNo,                // 同一业务重试保持不变。
		"operator_code": row.OperatorCode,              // 由原指令确定目标分站。
		"sender_id":     fmt.Sprint(row.SenderID),      // 原总站管理员ID，字符串保留整数精度。
		"revision":      fmt.Sprint(command.Revision),  // 本次计划版本，不读取新计划覆盖它。
		"action":        command.Action,                // apply、open或kick。
		"starts_at":     fmt.Sprint(command.StartsAt),  // 计划开始Unix毫秒。
		"ends_at":       fmt.Sprint(command.EndsAt),    // 预计结束Unix毫秒。
		"notify_before": command.NotifyBefore,          // 是否提前120秒提醒。
		"messages":      command.Messages,              // 原语言文案随同一指令下发，不经WS发给浏览器。
		"created_at":    fmt.Sprint(command.CreatedAt), // 原指令签发时间，用于判断踢线是否过期。
	}
	// 只有新快照明确要求开放才携带标记，旧投递保持原参数和幂等摘要。
	if command.SyncOpen {
		fields["sync_open"] = true
	}
	// 默认手动时保留原有消息格式，避免旧投递重试出现参数冲突。
	if command.AutoOpen {
		fields["auto_open"] = true
	}
	params, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}

	// 对齐 node-dispatch 的 Message 和 TaskDispatchData，任务编号用等长 UUID 占位。
	// params 在节点消息里是原始 JSON，计入所有语言、转义和外层字段的实际字节数。
	frame, err := json.Marshal(map[string]any{
		"type": "task_dispatch", // 原节点任务下发消息。
		"data": map[string]any{
			"task_no":   uuid.Nil.String(),            // 调度生成的 UUID 固定为 36 字节。
			"target":    "operator-base",              // 分站维护执行服务。
			"task_type": "APPLY_OPERATOR_MAINTENANCE", // 仅限维护任务。
			"params":    json.RawMessage(params),      // 与下发使用同一份参数。
		},
	})
	if err != nil {
		return nil, err
	}
	if len(frame) > 32<<10 {
		return nil, status.Error(codes.InvalidArgument, "维护指令超过32 KiB，请缩减多语言文案后重新提交")
	}
	return params, nil
}
