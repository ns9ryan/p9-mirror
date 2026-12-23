package task

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/noticetask"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
)

// SaveNodeNoticeReceipt 核对当前分站节点归属及启用状态，再核对持久化的下发节点和尝试编号。
func (s *Service) SaveNodeNoticeReceipt(ctx context.Context, nodeCode string, in protocol.NoticeReceiptData) error {
	if err := validateNoticeReceipt(in); err != nil {
		return err
	}
	// 读取当前分站归属的启用节点，拒绝其他节点代替该分站确认保存。
	target, err := s.noticeNode(ctx, in.OperatorCode)
	if ent.IsNotFound(err) {
		return status.Error(codes.PermissionDenied, "分站未绑定启用的节点")
	}
	if err != nil {
		return err
	}
	if target.Code != nodeCode {
		return status.Error(codes.PermissionDenied, "通知回执分站不属于当前节点")
	}
	return s.SaveNoticeReceipt(ctx, nodeCode, in) // 归属校验后复用原子回执更新，核对尝试编号及状态。
}

// SaveNoticeReceipt 绑定分站、下发身份和最近一次下发编号；原子更新避免旧失败覆盖成功。
func (s *Service) SaveNoticeReceipt(ctx context.Context, instanceID string, in protocol.NoticeReceiptData) (err error) {
	if err := validateNoticeReceipt(in); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			s.WakeNotices() // 回执成功保存后重算下一次任务时间，不提前重发。
		}
	}()
	update := s.receiptUpdate(in, instanceID) // 仅构造带身份条件的UPDATE；各分支Exec时才实际写库。
	if in.Success {
		// 只有分站保存成功的有效回执才能确认完成；保留接收时间并停止后续下发。
		return update.
			SetStatus(3).                                       // 只有分站RPC核实成功才能到达此状态。
			SetReceivedAt(time.UnixMilli(in.ReceivedAt).UTC()). // 保留首次保存时间。
			SetLastError("").                                   // 清除历史失败原因。
			ClearNextAttemptAt().                               // 成功不再下发。
			Exec(ctx)
	}
	if in.Retryable {
		// 核对原任务有效期，过期的结果未知任务降低为5分钟核对，不误报最终失败。
		row, err := s.NoticeStatus(ctx, protocol.NoticeStatusQuery{
			DeliveryNo:   in.DeliveryNo,   // 原投递编号。
			MessageID:    in.MessageID,    // 原通知ID。
			OperatorCode: in.OperatorCode, // 已核对节点归属的分站。
		})
		if err != nil {
			return err
		}
		next, reason := noticeRetry(row.ExpiresAt, 30*time.Second, "分站暂时无法确认保存，等待重试")
		return update.
			Where(noticetask.StatusIn(1, 2)).
			SetStatus(2).           // 临时失败继续按原编号发送。
			SetNextAttemptAt(next). // 临时故障30秒，过期待确认5分钟。
			SetLastError(reason).   // 不把暂时故障伪装为最终失败。
			Exec(ctx)
	}
	return s.savePermanentReceiptError(ctx, update, in)
}

// validateNoticeReceipt 校验分站回执的字段和时间，拒绝伪造或不完整结果。
func validateNoticeReceipt(in protocol.NoticeReceiptData) error {
	if !noticeDeliveryPattern.MatchString(in.AttemptID) || !noticeDeliveryPattern.MatchString(in.DeliveryNo) ||
		in.MessageID <= 0 ||
		(in.Success && (in.ReceivedAt <= 0 || in.ReceivedAt > time.Now().Add(time.Minute).UnixMilli())) ||
		(!in.Success && in.ReceivedAt != 0) || (in.Success && in.Retryable) {
		return status.Error(codes.InvalidArgument, "通知回执字段无效")
	}
	return nil
}

// receiptUpdate 绑定投递、分站、下发节点和尝试编号，旧节点或旧尝试不能更新当前任务。
func (s *Service) receiptUpdate(in protocol.NoticeReceiptData, instanceID string) *ent.NoticeTaskUpdate {
	return s.db.NoticeTask.Update().
		Where(
			noticetask.DeliveryNoEQ(in.DeliveryNo),
			noticetask.MessageIDEQ(in.MessageID),
			noticetask.OperatorCodeEQ(in.OperatorCode),
			noticetask.InstanceIDEQ(instanceID),
			noticetask.AttemptIDEQ(in.AttemptID),
			noticetask.StatusIn(1, 2),
		).
		ClearLeaseToken(). // 回执持久化后释放发送方仍持有的占用。
		ClearLeaseUntil()  // 旧发送方不得覆盖当前结果。
}

// savePermanentReceiptError 处理参数、身份或内容冲突，不保存客户端的原始错误文本。
func (s *Service) savePermanentReceiptError(ctx context.Context, update *ent.NoticeTaskUpdate, in protocol.NoticeReceiptData) error {
	state := int64(4)
	reason := "分站拒绝保存通知，请核对内容和服务身份"
	// 查询原任务有效期，区分接收端永久拒绝与通知已过期，统一保存可对外展示的原因。
	row, err := s.NoticeStatus(ctx, protocol.NoticeStatusQuery{
		DeliveryNo:   in.DeliveryNo,   // 原投递编号。
		MessageID:    in.MessageID,    // 原通知ID。
		OperatorCode: in.OperatorCode, // 认证分站。
	})
	if err != nil {
		return err
	}
	if row.ExpiresAt != nil && !row.ExpiresAt.After(time.Now()) {
		state = 5
		reason = "通知已过期，分站未确认保存"
	}
	return update.
		Where(noticetask.StatusIn(1, 2)).
		SetStatus(state).     // 参数身份错误或已确认过期。
		SetLastError(reason). // 对外通用原因。
		ClearNextAttemptAt(). // 永久错误不自动重试。
		Exec(ctx)
}

// NoticeStatus 查询持久化结果，供总站断线重连后继续确认，不消费或清除回执。
func (s *Service) NoticeStatus(ctx context.Context, in protocol.NoticeStatusQuery) (*ent.NoticeTask, error) {
	if !noticeDeliveryPattern.MatchString(in.DeliveryNo) || in.MessageID <= 0 || in.OperatorCode == "" {
		return nil, status.Error(codes.InvalidArgument, "通知查询标识无效")
	}
	// 按投递编号、通知ID和分站编码同时限定查询，只读持久化结果，不消费或删除任务。
	return s.db.NoticeTask.Query().
		Where(
			noticetask.DeliveryNoEQ(in.DeliveryNo),
			noticetask.MessageIDEQ(in.MessageID),
			noticetask.OperatorCodeEQ(in.OperatorCode),
		).
		Only(ctx)
}
