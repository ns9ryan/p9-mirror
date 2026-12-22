package activityservicelogic

import (
	"context"
	"strings"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/admin"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOrderLogic {
	return &GetOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetOrder 活动订单详情
func (l *GetOrderLogic) GetOrder(in *activitypb.GetActivityOrderReq) (*activitypb.GetActivityOrderResp, error) {
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	orderNo := strings.TrimSpace(in.GetOrderNo())
	if orderNo == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	adminServ := admin.NewService(l.svcCtx.DB)
	detail, err := adminServ.GetActivityOrderDetail(l.ctx, orderNo, strings.TrimSpace(in.GetLang()))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.RpcErr(xerr.EntNotFound(i18n.OrderNotFound, err))
		}
		return nil, xerr.RpcErr(err)
	}

	items, err := adminServ.ListActivityOrderItems(l.ctx, detail.ID)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	currencyCode := ""
	if info, err := l.svcCtx.OperatorBaseRpc.GetOperatorInfo(l.ctx, &operatorpb.GetOperatorInfoRequest{}); err != nil {
		l.Errorf("get operator info failed order_no=%s err=%v", orderNo, err)
	} else {
		currencyCode = info.GetSettlementCurrencyCode()
	}

	memberID := int64(0)
	if detail.MemberCode != "" {
		member, err := l.svcCtx.MemberRpc.GetBasicInfo(ctxdata.WithClaims(l.ctx, claims), &memberpb.GetMemberContextRequest{
			MemberCode: detail.MemberCode,
		})
		if err != nil {
			l.Errorf("get member basic info failed order_no=%s member_code=%s err=%v", orderNo, detail.MemberCode, err)
		} else if member != nil {
			memberID = member.GetId()
		}
	}

	pbItems := make([]*activitypb.ActivityOrderItemDetail, 0, len(items))
	for _, item := range items {
		pbItems = append(pbItems, &activitypb.ActivityOrderItemDetail{
			Id:             item.ID,
			RewardAmount:   item.RewardAmount,
			ActivityType:   int32(item.ActivityType),
			ActivityRound:  int32(item.ActivityRound),
			IdempotencyKey: item.IdempotencyKey,
			CreatedAtSec:   item.CreatedAt.Unix(),
		})
	}

	order := &activitypb.ActivityOrderDetail{
		OrderNo:            detail.OrderNo,
		ActivityId:         detail.ActivityID,
		ActivityName:       detail.ActivityName,
		CycleMode:          int32(detail.CycleMode),
		Type:               int32(detail.Type),
		CurrencyCode:       currencyCode,
		RewardsTotal:       detail.RewardsTotal,
		WageringMultiplier: int32(detail.WageringMultiplier),
		WageringBase:       int32(detail.WageringBase),
		AppliedAtSec:       unixSecPtr(detail.AppliedAt),
		CreatedAtSec:       unixSecPtr(timePtrOrNil(detail.CreatedAt)),
		PayoutAtSec:        unixSecPtr(detail.PayoutAt),
		MemberId:           memberID,
		MemberCode:         detail.MemberCode,
		Status:             int32(detail.Status),
		ClaimType:          int32(detail.ClaimType),
		PayoutMode:         int32(detail.PayoutMode),
		PayoutTiming:       int32(detail.PayoutTiming),
		Remark:             detail.Remark,
		Items:              pbItems,
	}
	return &activitypb.GetActivityOrderResp{Order: order}, nil
}

func timePtrOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
