package memberlogic

import (
	"context"

	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchGetMemberCodesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchGetMemberCodesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchGetMemberCodesLogic {
	return &BatchGetMemberCodesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量查询会员对外编号
func (l *BatchGetMemberCodesLogic) BatchGetMemberCodes(in *memberpb.BatchGetMemberCodesRequest) (*memberpb.BatchGetMemberCodesResponse, error) {
	// todo: add your logic here and delete this line

	return &memberpb.BatchGetMemberCodesResponse{}, nil
}
