package membernoticeservicelogic

import (
	"context"
	stdsql "database/sql"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type DetailForOperatorLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewDetailForOperatorLogic 构造本站管理员的通知详情查询逻辑。
func NewDetailForOperatorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DetailForOperatorLogic {
	return &DetailForOperatorLogic{
		ctx:    ctx,                   // 当前请求和内部认证身份。
		svcCtx: svcCtx,                // 复用消息数据库。
		Logger: logx.WithContext(ctx), // 关联详情查询日志。
	}
}

// 查询认证分站的原通知完整正文及投递汇总，不改变个人已读状态。
func (l *DetailForOperatorLogic) DetailForOperator(in *membernoticepb.MemberNoticeRecordDetailRequest) (*membernoticepb.MemberNoticeRecordDetailResponse, error) {
	filter, err := normalizeMemberRecord(l.ctx, nil) // 复用本站身份及固定查询时刻，不接受外部站点。
	if err != nil {
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	// 正文及投递汇总共用只读快照；失败释放事务，不执行消息发送。
	tx, err := l.svcCtx.DB.BeginTx(l.ctx, &stdsql.TxOptions{
		Isolation: stdsql.LevelRepeatableRead, // 正文与统计保持一致。
		ReadOnly:  true,                       // 数据库禁止写入。
	})
	if err != nil {
		return nil, recordError(l.Logger, err)
	}
	defer tx.Rollback() // 未成功结束时释放只读事务。
	row, err := tx.Client().MemberNotice.Query().
		Where(membernotice.IDEQ(in.Id), membernotice.OperatorCodeEQ(filter.operator), membernotice.DeletedAtIsNil()).
		Only(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err) // 不存在和跨站统一404。
	}
	totals, err := recordTotals(l.ctx, tx.Client(), []*ent.MemberNotice{row}, filter)
	if err != nil {
		return nil, recordError(l.Logger, err)
	}
	item, err := memberRecordInfo(row, totals[row.ID], filter.now)
	if err != nil {
		return nil, recordError(l.Logger, err)
	}
	item.ContentsTruncated = false     // 与列表摘要明确区分。
	if err = tx.Commit(); err != nil { // 结束只读事务，不标记已读。
		return nil, recordError(l.Logger, err)
	}
	return &membernoticepb.MemberNoticeRecordDetailResponse{
		Notice: item, // 本站原通知及同快照汇总。
	}, nil
}
