package turnoverservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/turnoverpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMemberTurnoverStatLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetMemberTurnoverStatLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMemberTurnoverStatLogic {
	return &GetMemberTurnoverStatLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: turnover 获取会员流水统计
func (l *GetMemberTurnoverStatLogic) GetMemberTurnoverStat(in *turnoverpb.GetMemberTurnoverStatReq) (*turnoverpb.GetMemberTurnoverStatResp, error) {
	resp, err := l.svcCtx.Finance.GetMemberTurnoverStat(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
