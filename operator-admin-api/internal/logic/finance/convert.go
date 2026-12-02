package finance

import (
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/turnoverpb"
)

func DepositOrderListItemFromPB(in *memberdepositorderpb.MemberDepositOrderListItem, selfUID int64) types.MemberDepositOrderListItem {
	if in == nil {
		return types.MemberDepositOrderListItem{}
	}
	return types.MemberDepositOrderListItem{
		Id:                   in.Id,
		OrderNo:              in.GetOrderNo(),
		MemberId:             in.MemberId,
		MemberCode:           in.MemberCode,
		MemberAccount:        in.MemberAccount,
		MemberLevelName:      in.MemberLevelName,
		CreateAt:             in.CreateAt,
		DepositCurrency:      in.DepositCurrency,
		DepositAmount:        float64(in.DepositAmount),
		DepositType:          in.DepositType,
		ReceivedAmount:       float64(in.ReceivedAmount),
		FeeAmount:            float64(in.FeeAmount),
		ActualReceivedAmount: float64(in.ActualReceivedAmount),
		ThirdPartyOrderNo:    in.GetThirdPartyOrderNo(),
		PaymentReceiveInfo:   in.GetPaymentReceiveInfo(),
		PaymentSendInfo:      in.GetPaymentSendInfo(),
		Status:               in.Status,
		ReviewerId:           in.ReviewerId,
		ReviewerUtype:        in.ReviewerUtype,
		ClaimedAt:            in.ClaimedAt,
		AuditorUid:           in.AuditorUid,
		AuditorUsername:      in.AuditorUsername,
		AuditedAt:            in.AuditedAt,
		CreateIp:             in.CreateIp,
		BonusRatio:           in.BonusRatio,
		BonusAmount:          float64(in.BonusAmount),
	}
}

func DepositOrderListItemsFromPB(in []*memberdepositorderpb.MemberDepositOrderListItem, selfUID int64) []types.MemberDepositOrderListItem {
	out := make([]types.MemberDepositOrderListItem, 0, len(in))
	for _, it := range in {
		if it == nil {
			continue
		}
		out = append(out, DepositOrderListItemFromPB(it, selfUID))
	}
	return out
}

func TurnoverListItemFromPB(in *turnoverpb.TurnoverListItem) types.TurnoverListItem {
	if in == nil {
		return types.TurnoverListItem{}
	}
	return types.TurnoverListItem{
		Id:              in.Id,
		MemberId:        in.MemberId,
		MemberAccount:   in.MemberAccount,
		MemberLevelName: in.MemberLevelName,
		ConsumeAmount:   float64(in.ConsumeAmount),
		ConsumeCurrency: in.ConsumeCurrency,
		ConsumeType:     in.ConsumeType,
		ConsumeAt:       in.ConsumeAt,
		BalanceBefore:   float64(in.BalanceBefore),
		BalanceAfter:    float64(in.BalanceAfter),
		BalanceCurrency: in.BalanceCurrency,
		AgentId:         in.AgentId,
		WalletId:        in.WalletId,
		Notes:           in.GetNotes(),
		CreatedAt:       in.CreatedAt,
		GameId:          in.GetGameId(),
		OrderNo:         in.GetOrderNo(),
	}
}

func TurnoverListItemsFromPB(in []*turnoverpb.TurnoverListItem) []types.TurnoverListItem {
	out := make([]types.TurnoverListItem, 0, len(in))
	for _, it := range in {
		if it == nil {
			continue
		}
		out = append(out, TurnoverListItemFromPB(it))
	}
	return out
}
