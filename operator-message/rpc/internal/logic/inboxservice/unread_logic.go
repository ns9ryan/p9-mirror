package inboxservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type UnreadLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUnreadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnreadLogic {
	return &UnreadLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 查询当前管理员未读数量，不写库。
func (l *UnreadLogic) Unread(in *inboxpb.UnreadCountRequest) (*inboxpb.UnreadCountResponse, error) {
	claims, err := inboxIdentity(l.ctx)
	if err != nil {
		return nil, err
	}
	// 删除或阅读时间任一有值都排除，未读直接清空后不会留下红点。
	count, err := visibleNotices(l.svcCtx.DB, claims, time.Now().UTC()).
		Where(excludeNoticeStates(claims, true)).
		Count(l.ctx)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	return &inboxpb.UnreadCountResponse{
		Count: int64(count), // 当前账号未读数量。
	}, nil
}
