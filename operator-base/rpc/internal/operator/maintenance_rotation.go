package operator

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-base/rpc/ent"
	"oa.98ent.com/p9/operator-base/rpc/ent/maintenanceevent"
	"oa.98ent.com/p9/operator-base/rpc/ent/operatormaintenance"
	pb "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// PrepareMaintenanceRotation 先保存本页会话摘要，Core更新成功但回执丢失时仍沿用旧快照。
func (s *Service) PrepareMaintenanceRotation(ctx context.Context, in *pb.PrepareMaintenanceRotationReq) (*pb.MaintenanceEvent, error) {
	if err := s.AuthorizeMaintenance(ctx); err != nil {
		return nil, err
	}
	if in.GetEventId() <= 0 || in.GetCursor() < 0 || len(in.GetUsers()) > 200 {
		return nil, status.Error(codes.InvalidArgument, "维护事件或快照数量无效")
	}
	if err := validateRotationUsers(in); err != nil {
		return nil, err
	}
	ctx = ctxdata.SkipTenant(ctx) // 服务身份已验证，事件归属仍由下方计划版本核对。
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // 快照、版本检查失败时不提交。
	row, err := lockRotationEvent(ctx, tx, in.EventId, in.Cursor)
	if err != nil {
		return nil, err
	}
	if !row.RotationReady {
		encoded, encodeErr := json.Marshal(in.Users) // 只存本页快照，不写日志或下发浏览器。
		if encodeErr != nil {
			return nil, encodeErr
		}
		if err = tx.MaintenanceEvent.UpdateOne(row).
			SetRotationUsers(encoded).                // 首次本页的Salt摘要，重试不重新取快照。
			SetRotationReady(true).                   // 先保存快照，再允许agent调用Core。
			SetRotationLastPage(len(in.Users) < 200). // 少于200人代表原始查询的最后一页。
			Exec(ctx); err != nil {
			return nil, err
		}
		row.RotationUsers, row.RotationReady = encoded, true
		row.RotationLastPage = len(in.Users) < 200
	}
	result := &pb.MaintenanceEvent{
		Id:               row.ID,               // base持久化的任务编号。
		OperatorCode:     row.OperatorCode,     // 仅操作当前分站。
		Revision:         row.Revision,         // 当前计划版本。
		Kind:             row.Kind,             // 开始或立即踢线。
		RotationCursor:   row.RotationCursor,   // 重试沿用相同页。
		RotationLastPage: row.RotationLastPage, // 末页标记不会因分段保存而丢失。
		RotationReady:    row.RotationReady,    // 快照已准备。
	}
	if err = json.Unmarshal(row.RotationUsers, &result.RotationUsers); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

// CompleteMaintenanceRotation 保存本页已处理的连续进度，最后一页全部完成才允许发送踢线提醒。
func (s *Service) CompleteMaintenanceRotation(ctx context.Context, in *pb.CompleteMaintenanceRotationReq) error {
	if err := s.AuthorizeMaintenance(ctx); err != nil {
		return err
	}
	if in.GetEventId() <= 0 || in.GetCursor() < 0 {
		return status.Error(codes.InvalidArgument, "维护事件无效")
	}
	ctx = ctxdata.SkipTenant(ctx)
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 页进度和计划完成标记一起提交。
	row, err := lockRotationEvent(ctx, tx, in.EventId, in.Cursor)
	if err != nil {
		return err
	}
	if !row.RotationReady {
		return tx.Commit()
	} // 同一页重复完成不改变下页进度。
	var users []*pb.MaintenanceSession
	if err = json.Unmarshal(row.RotationUsers, &users); err != nil {
		return err
	}
	count, err := rotationProcessedCount(in.ProcessedCount, len(users))
	if err != nil {
		return err
	}
	done := row.RotationLastPage && count == len(users)
	cursor := in.Cursor
	if count > 0 {
		cursor = users[count-1].UserId
	}
	// 只丢弃已确认处理的连续前缀；中途超时保存余下摘要，下次不会再次踢掉新登录。
	remaining, err := json.Marshal(users[count:])
	if err != nil {
		return err
	}
	if err = tx.MaintenanceEvent.UpdateOne(row).
		SetRotationCursor(cursor).            // 只推进已处理的连续部分。
		SetRotationUsers(remaining).          // 未处理用户保留原会话摘要。
		SetRotationReady(count < len(users)). // 满页完成后取下一页，不足页完成后结束。
		SetLogoutCompleted(done).             // 原末页全部处理后才能转发退出提醒。
		Exec(ctx); err != nil {
		return err
	}
	if err := markMaintenanceStarted(ctx, tx, row, done); err != nil {
		return err
	}
	return tx.Commit()
}

// lockRotationEvent 先锁计划再锁事件，和保存、取消计划保持同一顺序，旧版本不推进。
func lockRotationEvent(ctx context.Context, tx *ent.Tx, eventID, cursor int64) (*ent.MaintenanceEvent, error) {
	row, err := tx.MaintenanceEvent.Get(ctx, eventID)
	if err != nil {
		return nil, err
	}
	count, err := tx.OperatorMaintenance.Update().
		Where(operatormaintenance.OperatorCodeEQ(row.OperatorCode), operatormaintenance.RevisionEQ(row.Revision)).
		SetRevision(row.Revision). // 版本不变，只取得本计划行锁。
		Save(ctx)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, status.Error(codes.FailedPrecondition, "维护版本已变化")
	}
	count, err = tx.MaintenanceEvent.Update().
		Where(maintenanceevent.IDEQ(eventID), maintenanceevent.RotationCursorEQ(cursor),
						maintenanceevent.AcknowledgedEQ(false), maintenanceevent.LogoutCompletedEQ(false)).
		SetRotationCursor(cursor). // 原游标须匹配，不能把新进度写回旧页。
		Save(ctx)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, status.Error(codes.FailedPrecondition, "维护任务进度已变化")
	}
	row, err = tx.MaintenanceEvent.Get(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if row.Kind != "maintenance_started" && row.Kind != "force_logout" {
		return nil, status.Error(codes.InvalidArgument, "该事件不执行Salt更新")
	}
	if row.Kind == "force_logout" && time.Since(row.CreatedAt) > 5*time.Minute {
		return nil, status.Error(codes.FailedPrecondition, "踢线任务已过期")
	}
	return row, nil
}

// validateRotationUsers 本页ID必须严格递增；摘要格式在写快照前检查，不读取真实Salt。
func validateRotationUsers(in *pb.PrepareMaintenanceRotationReq) error {
	last := in.Cursor // 每页按用户ID递增，重试不增加管理员范围。
	for _, user := range in.Users {
		_, decodeErr := hex.DecodeString(user.GetSaltHash())
		if user.GetUserId() <= last || len(user.GetSaltHash()) != 64 || decodeErr != nil {
			return status.Error(codes.InvalidArgument, "管理员会话快照无效")
		}
		last = user.UserId
	}
	return nil
}

// rotationProcessedCount 保留0确认整页的旧契约，拒绝超出当前剩余快照的人数。
func rotationProcessedCount(processed int32, remaining int) (int, error) {
	count := int(processed)
	if count == 0 {
		count = remaining
	} // 保留整页确认语义；空页也可以完成。
	if count < 0 || count > remaining {
		return 0, status.Error(codes.InvalidArgument, "本页已处理人数无效")
	}
	return count, nil
}

// markMaintenanceStarted 只有当前版本的开始事件完成后，才更新公开状态中的踢线完成标记。
func markMaintenanceStarted(ctx context.Context, tx *ent.Tx, row *ent.MaintenanceEvent, done bool) error {
	if done && row.Kind == "maintenance_started" {
		if err := tx.OperatorMaintenance.Update().
			Where(operatormaintenance.OperatorCodeEQ(row.OperatorCode),
						operatormaintenance.RevisionEQ(row.Revision)).
			SetStarted(true). // 当前版本的管理员会话作废已完成。
			Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
