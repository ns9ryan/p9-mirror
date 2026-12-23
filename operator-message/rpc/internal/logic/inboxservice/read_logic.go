package inboxservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent/noticeread"
	"oa.98ent.com/p9/operator-message/rpc/ent/operatornotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type ReadLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadLogic {
	return &ReadLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 幂等保存当前管理员首次阅读时间。
func (l *ReadLogic) Read(in *inboxpb.ReadNoticeRequest) (*inboxpb.ReadNoticeResponse, error) {
	claims, err := inboxIdentity(l.ctx)
	if err != nil {
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	// 先核对有效通知归属，再执行唯一键幂等写入，不修改通知正文。
	if _, err = visibleNotices(l.svcCtx.DB, claims, time.Now().UTC()).
		Where(operatornotice.IDEQ(in.Id)).
		Only(l.ctx); err != nil {
		return nil, inboxError(l.Logger, err)
	}
	// 复用个人状态幂等写入，只补首次阅读时间，不覆盖清空状态或修改通知正文。
	err = saveNoticeStates(l.ctx, l.svcCtx.DB, claims, []int64{in.Id}, noticeChange{
		at: time.Now().UTC().Truncate(time.Millisecond), // 首次阅读的UTC毫秒时间，不额外开启跨语句事务。
	})
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	// 写入或冲突忽略后，重新查出持久化记录，重复请求仍返回原来的首次阅读时间。
	row, err := l.svcCtx.DB.NoticeRead.Query().
		Where(noticeread.OperatorCodeEQ(claims.OperatorCode), noticeread.UserIDEQ(claims.UserID),
			noticeread.NoticeIDEQ(in.Id)).
		Only(l.ctx)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	if row.DeletedAt != nil { // 核对期间被并发清空，不恢复通知，也不误报标记已读成功。
		return nil, status.Error(codes.NotFound, "通知不存在或已过期")
	}
	if row.ReadAt == nil {
		return nil, status.Error(codes.Internal, "通知阅读状态无效，请稍后重试")
	}
	return &inboxpb.ReadNoticeResponse{
		ReadAt: row.ReadAt.UnixMilli(), // 重复调用返回原时间。
	}, nil
}
