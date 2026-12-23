package membernoticeservicelogic

import (
	"context"
	stdsql "database/sql"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type ReceiversForOperatorLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewReceiversForOperatorLogic 构造本站管理员的收件人及投递明细查询逻辑。
func NewReceiversForOperatorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReceiversForOperatorLogic {
	return &ReceiversForOperatorLogic{
		ctx:    ctx,                   // 当前认证身份及取消信号。
		svcCtx: svcCtx,                // 本服务消息数据库。
		Logger: logx.WithContext(ctx), // 关联明细查询日志。
	}
}

// 分页查询认证分站指定通知的原接收会员及投递明细，不改变发送或阅读状态。
func (l *ReceiversForOperatorLogic) ReceiversForOperator(in *membernoticepb.ListMemberNoticeReceiversRequest) (*membernoticepb.ListMemberNoticeReceiversResponse, error) {
	// 复用本站身份和分页上限校验，不接受请求指定分站或管理员。
	filter, err := normalizeMemberRecord(l.ctx, &membernoticepb.ListMemberNoticeRecordsRequest{
		Page:     in.GetPage(),     // 非正数使用1。
		PageSize: in.GetPageSize(), // 非正数使用20，最大100。
	})
	if err != nil {
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	// 原通知归属、总数及明细共用只读快照，不领取任务或更新会员状态。
	tx, err := l.svcCtx.DB.BeginTx(l.ctx, &stdsql.TxOptions{
		Isolation: stdsql.LevelRepeatableRead, // 分页数据与统计保持一致。
		ReadOnly:  true,                       // 禁止写入数据库。
	})
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	defer tx.Rollback() // 任一步失败释放只读事务，不产生写入。
	row, err := tx.Client().MemberNotice.Query().
		Where(membernotice.IDEQ(in.Id), membernotice.OperatorCodeEQ(filter.operator), membernotice.DeletedAtIsNil()).
		Only(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err) // 跨站和不存在统一返回404。
	}
	result, err := l.receiverRecords(tx.Client(), row, filter) // 查询原接收对象，包含会员已清空的历史。
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	if err = tx.Commit(); err != nil { // 结束只读事务，不改变发送或阅读状态。
		return nil, memberInboxError(l.Logger, err)
	}
	return result, nil
}

// receiverRecords 按会员ID升序分页，不将内部最近错误或租约信息返回给管理员。
func (l *ReceiversForOperatorLogic) receiverRecords(db *ent.Client, notice *ent.MemberNotice, filter memberRecordFilter) (*membernoticepb.ListMemberNoticeReceiversResponse, error) {
	query := db.MemberNoticeReceiver.Query().
		Where(membernoticereceiver.NoticeIDEQ(notice.ID), membernoticereceiver.OperatorCodeEQ(filter.operator))
	total, err := query.Clone().Count(l.ctx)
	if err != nil {
		return nil, err
	}
	rows, err := query.
		Order(ent.Asc(membernoticereceiver.FieldMemberID), ent.Asc(membernoticereceiver.FieldID)).
		Offset(int((filter.page - 1) * filter.size)).
		Limit(int(filter.size)).
		All(l.ctx)
	if err != nil {
		return nil, err
	}
	result := &membernoticepb.ListMemberNoticeReceiversResponse{
		List:  make([]*membernoticepb.MemberNoticeReceiver, 0, len(rows)), // 空页返回[]。
		Total: int64(total),                                               // 当前通知原接收关系数。
	}
	for _, row := range rows {
		result.List = append(result.List, memberReceiverRecord(row, notice, filter.now)) // 仅转换响应。
	}
	return result, nil
}

// memberReceiverRecord 未确认的过期任务仅在响应中标记过期，不修改MQTT重试或个人状态。
func memberReceiverRecord(row *ent.MemberNoticeReceiver, notice *ent.MemberNotice, now time.Time) *membernoticepb.MemberNoticeReceiver {
	item := &membernoticepb.MemberNoticeReceiver{
		MemberId:     row.MemberID,            // 本站原接收会员。
		Status:       row.Status,              // 持久化的提醒状态。
		AttemptCount: int64(row.AttemptCount), // 已尝试发布次数，含首次。
	}
	if item.Status == 0 && notice.ExpiresAt != nil && !notice.ExpiresAt.After(now) {
		item.Status = 3 // 已过期未确认，不再作为等待发送展示。
	}
	switch item.Status {
	case 0:
		if row.AttemptCount > 0 {
			item.ErrorMessage = "发布尚未确认，等待重试" // 不暴露底层连接错误。
		}
	case 2:
		item.ErrorMessage = "提醒发布失败，已停止重试"
	case 3:
		item.ErrorMessage = "通知已过期，未确认发布"
	}
	if row.BrokerAckedAt != nil {
		item.BrokerAckedAt = row.BrokerAckedAt.UnixMilli() // Broker确认毫秒，不表示会员收到。
	}
	if row.ReadAt != nil {
		item.ReadAt = row.ReadAt.UnixMilli() // 首次阅读毫秒，NULL保留0。
	}
	if row.DeletedAt != nil {
		item.ClearedAt = row.DeletedAt.UnixMilli() // 会员个人清空毫秒，不抹去投递历史。
	}
	return item
}
