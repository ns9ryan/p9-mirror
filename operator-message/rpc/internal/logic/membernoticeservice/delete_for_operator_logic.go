package membernoticeservicelogic

import (
	"context"
	stdsql "database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type DeleteForOperatorLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewDeleteForOperatorLogic 构造本站管理员删除逻辑，不读取或写入数据库。
func NewDeleteForOperatorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteForOperatorLogic {
	return &DeleteForOperatorLogic{
		ctx:    ctx,                   // 已认证管理员及请求取消信号。
		svcCtx: svcCtx,                // 只使用本服务通知数据库。
		Logger: logx.WithContext(ctx), // 关联删除步骤及失败日志。
	}
}

// 本站管理员软删除通知并在同一事务终止待发送提醒；重复删除返回首次结果，不恢复正文或去重编号。
func (l *DeleteForOperatorLogic) DeleteForOperator(in *membernoticepb.DeleteMemberNoticeRequest) (_ *membernoticepb.DeleteMemberNoticeResponse, err error) {
	var snapshots audit.Snapshots
	// 统一审计只跟随本次管理员删除；事务失败不暴露未提交的前后状态。
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.notice.delete", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation("member_notice", businessErr)
	})()
	claims, err := operatorRecordIdentity(l.ctx) // 复用本站管理员身份校验，不接受业务凭据或会员身份。
	if err != nil {
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	tx, err := l.svcCtx.DB.Tx(l.ctx) // 开启同一事务，正文删除标记和待发送任务必须共同提交。
	if err != nil {
		return nil, l.deleteError(err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, stdsql.ErrTxDone) {
			l.Errorw("回滚会员通知删除事务失败", logx.Field("notice_id", in.Id), logx.Field("error", rollbackErr))
		}
	}() // 任一步失败回滚正文和任务，成功提交后不再产生回滚写入。
	now := time.Now().UTC().Truncate(time.Millisecond)              // 首次删除时刻，UTC毫秒；重复删除保留原时间。
	result, err := l.softDelete(tx, claims, in.Id, now, &snapshots) // 在事务中设置删除状态并停止全部待发送提醒。
	if err != nil {
		return nil, l.deleteError(err)
	}
	if err = tx.Commit(); err != nil { // 两张表一并提交成功后才返回；提交结果未知时允许按原ID重试。
		return nil, l.deleteError(err)
	}
	return result, nil
}

// softDelete 先条件更新正文以串行化同条通知的删除，再停止待发送任务；不改历史阅读或确认记录。
func (l *DeleteForOperatorLogic) softDelete(tx *ent.Tx, claims *ctxdata.Claims, id int64, now time.Time, snapshots *audit.Snapshots) (*membernoticepb.DeleteMemberNoticeResponse, error) {
	count, err := tx.MemberNotice.Update().
		Where(membernotice.IDEQ(id), membernotice.OperatorCodeEQ(claims.OperatorCode), membernotice.DeletedAtIsNil()).
		SetDeletedAt(now).           // 只设置首次删除UTC毫秒，不触碰原通知正文。
		SetDeletedBy(claims.UserID). // Core已验证的本站管理员ID。
		Save(l.ctx)
	if err != nil {
		return nil, err
	}
	// 条件UPDATE已执行但尚未提交；包含已删除记录以返回重复操作的首次结果，跨站或不存在仍报404。
	row, err := tx.MemberNotice.Query().
		Where(membernotice.IDEQ(id), membernotice.OperatorCodeEQ(claims.OperatorCode)).
		Select(membernotice.FieldID, membernotice.FieldDeletedAt).
		Only(l.ctx)
	if err != nil {
		return nil, err
	}
	// 复用当前事务已核实的通知记录，不另查正文；重复删除保留原状态和原删除时间。
	snapshots.TargetID = strconv.FormatInt(row.ID, 10)
	snapshots.Before = map[string]any{
		"deleted": count == 0, // 条件更新命中时，原记录必为未删除。
	}
	snapshots.After = map[string]any{
		"deleted":       true,                      // 软删除不物理移除正文。
		"deletedAt":     row.DeletedAt.UnixMilli(), // 首次删除Unix毫秒。
		"isDuplicate":   count == 0,                // 重复操作不新增删除次数。
		"affectedCount": count,                     // 本次新删除0或1条。
	}
	_, err = tx.MemberNoticeReceiver.Update().
		Where(membernoticereceiver.NoticeIDEQ(id), membernoticereceiver.OperatorCodeEQ(claims.OperatorCode),
						membernoticereceiver.StatusEQ(0)).
		SetStatus(2).                  // 待发送和重试任务统一终止，已确认、已过期等历史状态保留。
		SetLastError("管理员已删除通知，停止提醒"). // 固定内部说明，不保存正文、令牌或SQL。
		ClearLeaseToken().             // 撤销已领取任务，旧发送器后续条件更新不会生效。
		ClearLeaseUntil().             // 租约字段成对清空，不改变会员已读或个人清空时间。
		Save(l.ctx)
	if err != nil {
		return nil, err // 外层统一回滚正文删除和任务更新，不留下部分撤销状态。
	}
	return &membernoticepb.DeleteMemberNoticeResponse{
		Id:          row.ID,                    // 原通知和全部去重身份保留，不允许重试恢复通知。
		DeletedAt:   row.DeletedAt.UnixMilli(), // 原删除时刻，尚需外层成功提交才能返回给API。
		IsDuplicate: count == 0,                // 已删除时不改首次操作人和时间。
	}, nil
}

// deleteError 保留不存在、取消和超时语义，未知数据库错误仅记日志，不向前端暴露SQL。
func (l *DeleteForOperatorLogic) deleteError(err error) error {
	if ent.IsNotFound(err) {
		return status.Error(codes.NotFound, "通知不存在或不属于当前分站")
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	l.Errorw("软删除会员通知或停止待发送提醒失败", logx.Field("error", err))
	return status.Error(codes.Internal, "删除会员通知失败，请稍后重试")
}
