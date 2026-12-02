package order

import (
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
)

func toActivityOrderListItem(item *activitypb.ActivityOrderListItem) types.ActivityOrderListItem {
	if item == nil {
		return types.ActivityOrderListItem{}
	}
	return types.ActivityOrderListItem{
		OrderNo:          item.GetOrderNo(),
		ActivityId:       item.GetActivityId(),
		ActivityName:     item.GetActivityName(),
		Type:             item.GetType(),
		MemberCode:       item.GetMemberCode(),
		RewardsTotal:     item.GetRewardsTotal(),
		ChannelSource:    item.GetChannelSource(),
		PayoutMode:       item.GetPayoutMode(),
		Status:           item.GetStatus(),
		ClaimExpireAtSec: item.ClaimExpireAtSec,
		PayoutAtSec:      item.PayoutAtSec,
		AppliedAtSec:     item.AppliedAtSec,
		ApprovedAtSec:    item.ApprovedAtSec,
		ApproverUid:      item.GetApproverUid(),
		ClaimType:        item.GetClaimType(),
	}
}

func toActivityOrderAuditListItem(item *activitypb.ActivityOrderAuditListItem) types.ActivityOrderAuditListItem {
	if item == nil {
		return types.ActivityOrderAuditListItem{}
	}
	return types.ActivityOrderAuditListItem{
		OrderNo:       item.GetOrderNo(),
		ActivityId:    item.GetActivityId(),
		ActivityName:  item.GetActivityName(),
		Type:          item.GetType(),
		MemberCode:    item.GetMemberCode(),
		RewardsTotal:  item.GetRewardsTotal(),
		ChannelSource: item.GetChannelSource(),
		PayoutMode:    item.GetPayoutMode(),
		Status:        item.GetStatus(),
		AppliedAtSec:  item.AppliedAtSec,
	}
}

func toActivityOrderDetail(item *activitypb.ActivityOrderDetail) types.ActivityOrderDetail {
	if item == nil {
		return types.ActivityOrderDetail{}
	}
	items := make([]types.ActivityOrderItemDetail, 0, len(item.GetItems()))
	for _, row := range item.GetItems() {
		if row == nil {
			continue
		}
		items = append(items, types.ActivityOrderItemDetail{
			Id:             row.GetId(),
			RewardAmount:   row.GetRewardAmount(),
			ActivityType:   row.GetActivityType(),
			ActivityRound:  row.GetActivityRound(),
			IdempotencyKey: row.GetIdempotencyKey(),
			CreatedAtSec:   row.GetCreatedAtSec(),
		})
	}
	return types.ActivityOrderDetail{
		OrderNo:            item.GetOrderNo(),
		ActivityId:         item.GetActivityId(),
		ActivityName:       item.GetActivityName(),
		CycleMode:          item.GetCycleMode(),
		Type:               item.GetType(),
		CurrencyCode:       item.GetCurrencyCode(),
		RewardsTotal:       item.GetRewardsTotal(),
		WageringMultiplier: item.GetWageringMultiplier(),
		WageringBase:       item.GetWageringBase(),
		AppliedAtSec:       item.AppliedAtSec,
		CreatedAtSec:       item.CreatedAtSec,
		PayoutAtSec:        item.PayoutAtSec,
		MemberId:           item.GetMemberId(),
		MemberCode:         item.GetMemberCode(),
		Status:             item.GetStatus(),
		ClaimType:          item.GetClaimType(),
		PayoutMode:         item.GetPayoutMode(),
		PayoutTiming:       item.GetPayoutTiming(),
		Remark:             item.GetRemark(),
		Items:              items,
	}
}
