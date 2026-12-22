package activityservicelogic

import (
	"context"
	"strings"

	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/admin"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
)

type ListActivityStatsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListActivityStatsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListActivityStatsLogic {
	return &ListActivityStatsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ListActivityStats 活动统计列表
func (l *ListActivityStatsLogic) ListActivityStats(in *activitypb.ListActivityStatsReq) (*activitypb.ListActivityStatsResp, error) {
	if _, ok := ctxdata.OperatorClaimsFromCtx(l.ctx); !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	params := admin.ListActivityParams{
		Page:     in.GetPage(),
		PageSize: in.GetPageSize(),
		Name:     strings.TrimSpace(in.GetName()),
		Lang:     strings.TrimSpace(in.GetLang()),
	}
	if in.Id != nil {
		v := in.GetId()
		params.Id = &v
	}
	if in.Type != nil {
		v := in.GetType()
		params.Type = &v
	}
	if in.Status != nil {
		v := in.GetStatus()
		params.Status = &v
	}

	adminServ := admin.NewService(l.svcCtx.DB)
	rows, total, err := adminServ.ListActivityStats(l.ctx, params)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	list := make([]*activitypb.ActivityStatsListItem, 0, len(rows))
	for _, row := range rows {
		list = append(list, toActivityStatsListItem(row))
	}
	return &activitypb.ListActivityStatsResp{
		Total: total,
		List:  list,
	}, nil
}
