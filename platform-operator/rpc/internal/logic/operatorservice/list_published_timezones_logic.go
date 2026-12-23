package operatorservicelogic

import (
	"context"

	entoperator "oa.98ent.com/p9/platform-operator/rpc/ent/operator"
	"oa.98ent.com/p9/platform-operator/rpc/internal/consts"
	"oa.98ent.com/p9/platform-operator/rpc/internal/svc"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListPublishedTimezonesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListPublishedTimezonesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListPublishedTimezonesLogic {
	return &ListPublishedTimezonesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取所有已发布分站时区
func (l *ListPublishedTimezonesLogic) ListPublishedTimezones(in *operatorpb.ListPublishedTimezonesRequest) (*operatorpb.ListPublishedTimezonesResponse, error) {
	query := l.svcCtx.DB.Operator.Query().
		Select(entoperator.FieldCode, entoperator.FieldTimezoneCode).
		Where(entoperator.CreationStatusEQ(consts.CreationStatusComplete)).
		Where(entoperator.PublishStatusEQ(consts.PublishStatusPublished))
	list, err := query.All(l.ctx)
	if err != nil {
		return nil, err
	}
	resp := &operatorpb.ListPublishedTimezonesResponse{}
	for _, operator := range list {
		resp.List = append(resp.List, &operatorpb.OperatorTimezoneInfo{
			Code:         operator.Code,
			TimezoneCode: operator.TimezoneCode,
		})
	}
	return resp, nil
}
