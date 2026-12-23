package inboxservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/noticeread"
	"oa.98ent.com/p9/operator-message/rpc/ent/operatornotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type DetailLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DetailLogic {
	return &DetailLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 查询本站通知详情，不隐式标记已读。
func (l *DetailLogic) Detail(in *inboxpb.NoticeDetailRequest) (*inboxpb.NoticeDetailResponse, error) {
	claims, err := inboxIdentity(l.ctx)
	if err != nil {
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	// 其他站点和过期通知统一视为不存在，详情查询不写已读状态。
	row, err := visibleNotices(l.svcCtx.DB, claims, time.Now().UTC()).
		Where(operatornotice.IDEQ(in.Id)).
		Only(l.ctx)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	// 查询当前分站、当前管理员对该通知的阅读记录，未命中表示未读，不新增记录。
	read, err := l.svcCtx.DB.NoticeRead.Query().
		Where(noticeread.OperatorCodeEQ(claims.OperatorCode), noticeread.UserIDEQ(claims.UserID),
			noticeread.NoticeIDEQ(row.ID)).
		Only(l.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, inboxError(l.Logger, err)
	}
	info, err := noticeInfo(row, read, true) // true表示包含完整正文，已读状态由查询到的阅读记录决定。
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	return &inboxpb.NoticeDetailResponse{
		Notice: info, // 当前管理员的本站通知。
	}, nil
}
