package activityservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-activity/ent/activity"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/admin"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

func auditOrderSnapshot(ctx context.Context, svcCtx *svc.ServiceContext, order *types.ActivityOrder) map[string]any {
	snapshot := map[string]any{"memberCode": order.MemberCode, "activityId": order.ActivityID}
	lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	row, err := svcCtx.DB.Activity.Query().
		Where(activity.IDEQ(order.ActivityID), activity.OperatorCodeEQ(order.OperatorCode)).
		WithI18ns().
		Only(lookupCtx)
	if err != nil {
		logx.WithContext(ctx).Errorf("load activity name for order audit %s: %v", order.OrderNo, err)
		return snapshot
	}
	var names []admin.ActivityI18nInput
	for _, item := range row.Edges.I18ns {
		names = append(names, admin.ActivityI18nInput{Lang: item.Lang, Name: item.Name})
	}
	if name := admin.AuditActivityName(names); name != "" {
		snapshot["activityName"] = name
	}
	return snapshot
}
