package xpg

import (
	"context"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	vxpg "oa.98ent.com/p9/game-connector/pkg/vendors/xpg"

	"github.com/zeromicro/go-zero/core/logx"
)

type BalanceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// Player balance, in cents
func NewBalanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BalanceLogic {
	return &BalanceLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Balance returns the body to send: XpgBalanceRes, or a failure body.
func (l *BalanceLogic) Balance(req *types.XpgBalanceReq) any {
	bal, err := l.svcCtx.Flow.BalanceOf(l.ctx, vxpg.Code, req.Account, "")
	if err != nil {
		l.Errorf("[cb|xpg|u=%s] balance failed: %v", req.Account, err)
		return failure(codeError, "USER_NOT_EXISTS")
	}
	return balanceBody(req.Account, bal.Yuan)
}
