package operator

import (
	"context"
	"encoding/json"
	"time"

	"entgo.io/ent/dialect/sql"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-base/rpc/ent"
	"oa.98ent.com/p9/operator-base/rpc/ent/maintenanceevent"
	"oa.98ent.com/p9/operator-base/rpc/ent/operatormaintenance"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// PollMaintenance 由agent定期调用；本服务不新增启动后台，下游通知不可用不撤销已生效维护。
func (d *Service) PollMaintenance(ctx context.Context, in *maintenance.PollMaintenanceReq) (*maintenance.PollMaintenanceResp, error) {
	if err := d.AuthorizeMaintenance(ctx); err != nil {
		return nil, err
	}
	ctx = ctxdata.SkipTenant(ctx)                      // 本base全部分站候选，后续每条操作仍明确限定分站和版本。
	now := time.Now().UTC().Truncate(time.Millisecond) // 本轮计划时刻，UTC毫秒。
	// 自动到期、开始和提前提醒共用原有轮询；手动计划到点不自动结束。
	rows, err := d.db.OperatorMaintenance.Query().
		Where(operatormaintenance.ActionEQ("apply"), operatormaintenance.EndedEQ(false),
			operatormaintenance.Or(
				operatormaintenance.And(operatormaintenance.AutoOpenEQ(true), operatormaintenance.EndsAtLTE(now)),
				operatormaintenance.And(operatormaintenance.StartsAtLTE(now), maintenanceStartPending),
				operatormaintenance.And(operatormaintenance.StartsAtGT(now),
					operatormaintenance.StartsAtLTE(now.Add(120*time.Second)),
					operatormaintenance.NotifyBeforeEQ(true), operatormaintenance.NotifiedEQ(false)),
			)).
		Order(ent.Asc(operatormaintenance.FieldID)).
		Limit(50). // 每轮最多处理50个分站，剩余计划留给后续轮次。
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err = d.advanceMaintenance(ctx, row, now); err != nil {
			return nil, err
		}
	}
	result, err := d.pendingMaintenanceEvents(ctx, now, in) // 计划提交后按踢线优先级和上次尝试位置取事件。
	if err != nil {
		return nil, err
	}
	result.NextCheckAt, err = d.nextMaintenanceCheck(ctx, time.Now().UTC()) // 让agent按最近维护边界等待。
	if err != nil {
		return nil, err
	}
	return result, nil
}

// advanceMaintenance 同分站条件更新加行锁，版本变化时不执行旧计划；事件和状态共事务提交。
func (d *Service) advanceMaintenance(ctx context.Context, row *ent.OperatorMaintenance, now time.Time) error {
	tx, err := d.db.Tx(ctx) // 每个分站独立事务，状态和事件一起成功或回滚。
	if err != nil {
		return err
	}
	defer tx.Rollback() // 任一步失败回滚，下一轮可重试，不丢待通知事件。
	// 按原版本更新同一行来取得锁；期间版本变化就跳过本次旧计划。
	count, err := tx.OperatorMaintenance.Update().
		Where(operatormaintenance.IDEQ(row.ID), operatormaintenance.RevisionEQ(row.Revision)).
		SetRevision(row.Revision). // 保持版本值不变，只取得该版本记录的行锁。
		Save(ctx)
	if err != nil || count == 0 {
		return err
	}
	row, err = tx.OperatorMaintenance.Get(ctx, row.ID) // 获得锁后重读，避免多个agent重复踢线。
	if err != nil {
		return err
	}
	if row.Action != "apply" || row.Ended {
		return tx.Commit()
	}
	switch {
	case maintenanceExpired(row, now):
		// 先判断自动结束，离线错过整个窗口的计划不补发开始或踢线。
		err = openMaintenance(ctx, tx, row, row.EndsAt)
	case !now.Before(row.StartsAt) && (!row.Started || !row.IsActive):
		// 手动模式超过预计结束仍保持维护；旧版本已踢线时只补开关，不再次修改Salt或生成开始事件。
		// 同一计划行锁下检查已有开始任务，重复Poll不重复创建事件。
		err = startMaintenance(ctx, tx, row, now)
	case now.Before(row.StartsAt) && row.NotifyBefore && !row.Notified:
		err = maintenanceEvent(ctx, tx, row, "maintenance_warning", now)
		if err == nil {
			err = tx.OperatorMaintenance.UpdateOne(row).
				SetNotified(true). // 只表示提前事件已保存，不代表前端已收到。
				Exec(ctx)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit() // 状态与对应事件全部保存后才报告本轮处理成功。
}

// maintenanceEvent 保存到待通知表；这里只INSERT，不调用Redis、MQTT或其他RPC。
func maintenanceEvent(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, kind string, now time.Time) error {
	return tx.MaintenanceEvent.Create().
		SetOperatorCode(row.OperatorCode).                                           // 只提醒该分站后台。
		SetRevision(row.Revision).                                                   // 关联当前计划版本。
		SetLogoutCompleted(kind != "maintenance_started" && kind != "force_logout"). // 只有这两类需先使旧Token失效。
		SetMessages(append(json.RawMessage(nil), row.Messages...)).                  // 固化事件发生时的文案。
		SetKind(kind).                                                               // 开始、结束、提前提醒或立即踢线。
		SetStartsAt(row.StartsAt).                                                   // 关联计划的开始时间。
		SetEndsAt(row.EndsAt).                                                       // 关联计划的结束时间。
		SetCreatedAt(now).                                                           // 自动结束取计划截止时间，其他事件取生成时间。
		Exec(ctx)
}

// pendingMaintenanceEvents 丢弃旧版本及已失去时效的提醒，避免恢复连接后误发过期踢线。
func (d *Service) pendingMaintenanceEvents(ctx context.Context, now time.Time, in *maintenance.PollMaintenanceReq) (*maintenance.PollMaintenanceResp, error) {
	// 仅取未确认且仍属于当前版本的事件，旧版本保留记录但不再转发。
	query := d.db.MaintenanceEvent.Query().
		Where(maintenanceevent.AcknowledgedEQ(false), func(selector *sql.Selector) {
			table := sql.Table(operatormaintenance.Table)
			current := sql.Select(table.C(operatormaintenance.FieldID)).
				From(table).
				Where(sql.And(
					sql.ColumnsEQ(table.C(operatormaintenance.FieldOperatorCode), selector.C(maintenanceevent.FieldOperatorCode)),
					sql.ColumnsEQ(table.C(operatormaintenance.FieldRevision), selector.C(maintenanceevent.FieldRevision)),
					// 自动结束与开始共用版本，过期开始事件即使尚未确认也不能再下发。
					sql.Or(sql.NEQ(selector.C(maintenanceevent.FieldKind), "maintenance_started"),
						sql.And(sql.EQ(table.C(operatormaintenance.FieldEnded), false),
							sql.Or(sql.EQ(table.C(operatormaintenance.FieldAutoOpen), false),
								sql.GT(table.C(operatormaintenance.FieldEndsAt), now)))),
				))
			selector.Where(sql.Exists(current))
		})
	if in.GetLogoutOnly() {
		// 消息未配置时只推进踢线，已完成的提醒保留到消息配置恢复。
		query.Where(maintenanceevent.LogoutCompletedEQ(false))
	}
	// EXISTS 不产生重复行。先排未完成踢线，再在各组内从上次实际尝试的位置向后取，末尾回绕。
	rows, err := query.
		Unique(false).
		Order(ent.Asc(maintenanceevent.FieldLogoutCompleted), func(selector *sql.Selector) {
			selector.OrderExpr(sql.ExprFunc(func(builder *sql.Builder) {
				// ID 大于本组游标的记录排在前面，两个位置分别与整型主键比较。
				builder.WriteString("CASE WHEN ").
					Ident(selector.C(maintenanceevent.FieldLogoutCompleted)).
					WriteString(" THEN ").
					Ident(selector.C(maintenanceevent.FieldID)).
					WriteString(" <= ").
					Arg(in.GetNoticeAfterId()).
					WriteString(" ELSE ").
					Ident(selector.C(maintenanceevent.FieldID)).
					WriteString(" <= ").
					Arg(in.GetLogoutAfterId()).
					WriteString(" END")
			}))
		}, ent.Asc(maintenanceevent.FieldID)).
		Limit(50). // 两类事件合计最多50条，不改变回执数量上限。
		All(ctx)
	if err != nil {
		return nil, err
	}
	result := &maintenance.PollMaintenanceResp{Events: make([]*maintenance.MaintenanceEvent, 0, len(rows))}
	for _, row := range rows {
		// 自动到期的开始事件已由查询排除；提前提醒到开始时刻、单独踢线超过5分钟停止补发。
		stale := (row.Kind == "maintenance_warning" && !now.Before(row.StartsAt)) ||
			(row.Kind == "force_logout" && now.Sub(row.CreatedAt) > 5*time.Minute)
		if stale {
			if err = d.db.MaintenanceEvent.UpdateOne(row).
				SetAcknowledged(true). // 过期提醒停止重发，历史记录仍保留。
				Exec(ctx); err != nil {
				return nil, err
			}
			continue // 过期提醒只停止转发，不改变计划或用户登录。
		}
		item := &maintenance.MaintenanceEvent{
			Id:               row.ID,                   // 已提交事件ID，重复推送按此编号识别。
			OperatorCode:     row.OperatorCode,         // 事件所属分站。
			Revision:         row.Revision,             // 事件关联的维护版本。
			Kind:             row.Kind,                 // 交给opmess转发的事件类型。
			StartsAt:         row.StartsAt.UnixMilli(), // 计划开始Unix毫秒。
			EndsAt:           row.EndsAt.UnixMilli(),   // 计划结束Unix毫秒。
			LogoutCompleted:  row.LogoutCompleted,      // Salt处理完成后才发送退出提醒。
			RotationCursor:   row.RotationCursor,       // 当前页位置。
			RotationLastPage: row.RotationLastPage,     // 分段处理保留原末页判断。
			RotationReady:    row.RotationReady,        // 当前页快照是否已持久化。
		}
		if len(row.RotationUsers) > 0 {
			if err := json.Unmarshal(row.RotationUsers, &item.RotationUsers); err != nil {
				return nil, err
			}
		}
		result.Events = append(result.Events, item)
	}
	return result, nil
}

// nextMaintenanceCheck 按提前提醒、开始和自动结束中最早的待执行时刻安排下轮检查。
func (d *Service) nextMaintenanceCheck(ctx context.Context, now time.Time) (int64, error) {
	row, err := d.db.OperatorMaintenance.Query().
		Where(operatormaintenance.ActionEQ("apply"), operatormaintenance.EndedEQ(false),
			operatormaintenance.Or(maintenanceStartPending, operatormaintenance.AutoOpenEQ(true))).
		Select(operatormaintenance.FieldID, operatormaintenance.FieldStartsAt, operatormaintenance.FieldIsActive,
			operatormaintenance.FieldAutoOpen, operatormaintenance.FieldEndsAt,
			operatormaintenance.FieldStarted, operatormaintenance.FieldNotifyBefore, operatormaintenance.FieldNotified).
		Unique(false).
		Order(func(selector *sql.Selector) {
			// 按下一次实际执行时间排序，已开始的自动计划使用结束时刻。
			selector.OrderExpr(sql.ExprFunc(func(b *sql.Builder) {
				b.WriteString("CASE WHEN ").
					Ident(selector.C(operatormaintenance.FieldAutoOpen)).
					WriteString(" AND ").
					Ident(selector.C(operatormaintenance.FieldIsActive)).
					WriteString(" AND ").
					Ident(selector.C(operatormaintenance.FieldStartsAt)).
					WriteString(" <= ").
					Arg(now).
					WriteString(" THEN ").
					Ident(selector.C(operatormaintenance.FieldEndsAt)).
					WriteString(" WHEN ").
					Ident(selector.C(operatormaintenance.FieldNotifyBefore)).
					WriteString(" AND NOT ").
					Ident(selector.C(operatormaintenance.FieldNotified)).
					WriteString(" AND NOT ").
					Ident(selector.C(operatormaintenance.FieldStarted)).
					WriteString(" THEN ").
					Ident(selector.C(operatormaintenance.FieldStartsAt)).
					WriteString(" - INTERVAL '120 seconds' ELSE ").
					Ident(selector.C(operatormaintenance.FieldStartsAt)).
					WriteString(" END")
			}))
		}).
		First(ctx)
	if ent.IsNotFound(err) {
		return now.Add(30 * time.Second).UnixMilli(), nil
	}
	if err != nil {
		return 0, err
	}
	return maintenanceCheckAt(row, now), nil
}

// maintenanceCheckAt 自动计划开始后按结束时间唤醒，最长30秒补漏一次。
func maintenanceCheckAt(row *ent.OperatorMaintenance, now time.Time) int64 {
	next := now.Add(30 * time.Second)
	if row.IsActive && row.AutoOpen && !now.Before(row.StartsAt) {
		return min(next.UnixMilli(), row.EndsAt.UnixMilli())
	}
	if row.IsActive && row.Started {
		return next.UnixMilli()
	}
	if row.StartsAt.Before(next) {
		next = row.StartsAt
	}
	if row.NotifyBefore && !row.Notified && !row.Started {
		warning := row.StartsAt.Add(-120 * time.Second)
		if warning.Before(next) {
			next = warning
		}
	}
	return next.UnixMilli()
}

// maintenanceStartPending 同版本已有开始任务时等agent执行；重新保存的新版本仍须生成任务。
func maintenanceStartPending(selector *sql.Selector) {
	event := sql.Table(maintenanceevent.Table)
	started := sql.Select(event.C(maintenanceevent.FieldID)).
		From(event).
		Where(sql.And(
			sql.ColumnsEQ(event.C(maintenanceevent.FieldOperatorCode), selector.C(operatormaintenance.FieldOperatorCode)),
			sql.ColumnsEQ(event.C(maintenanceevent.FieldRevision), selector.C(operatormaintenance.FieldRevision)),
			sql.EQ(event.C(maintenanceevent.FieldKind), "maintenance_started"),
		))
	selector.Where(sql.Or(
		sql.EQ(selector.C(operatormaintenance.FieldIsActive), false),
		sql.And(sql.EQ(selector.C(operatormaintenance.FieldStarted), false), sql.Not(sql.Exists(started))),
	))
}

// startMaintenance 在同一计划锁内补建唯一开始事件；完成过踢线的旧记录只补维护开关。
func startMaintenance(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, now time.Time) error {
	var err error
	if !row.Started { // 尚未完成踢线时只补建缺失任务，已有任务由agent继续推进。
		exists, queryErr := tx.MaintenanceEvent.Query().
			Where(maintenanceevent.OperatorCodeEQ(row.OperatorCode),
				maintenanceevent.RevisionEQ(row.Revision), maintenanceevent.KindEQ("maintenance_started")).
			Exist(ctx)
		if queryErr != nil {
			return queryErr
		}
		if !exists {
			err = maintenanceEvent(ctx, tx, row, "maintenance_started", now)
		}
	}
	if err == nil {
		err = tx.OperatorMaintenance.UpdateOne(row).
			SetIsActive(true). // 到开始时间先开启维护，Salt完成状态由回执更新。
			Exec(ctx)
	}
	return err
}
