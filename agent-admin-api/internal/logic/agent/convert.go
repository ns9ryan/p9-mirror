package agent

import (
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

// AgentProfileFromPB 将 pb AgentProfile 转换为 HTTP 层类型
func AgentProfileFromPB(in *agentpb.AgentProfile) *types.AgentProfile {
	if in == nil {
		return &types.AgentProfile{}
	}
	return &types.AgentProfile{
		AgentId:           in.AgentId,
		Remark:            in.Remark,
		Status:            in.Status,
		RegisterSource:    in.RegisterSource,
		PromoCode:         in.PromoCode,
		ParentAccount:     in.ParentAccount,
		RegisterAt:        in.RegisterAt,
		LastLoginAt:       in.LastLoginAt,
		LastLoginIp:       in.LastLoginIp,
		LastLoginUdid:     in.LastLoginUdid,
		ShareRate:         in.ShareRate,
		LoginCount:        in.LoginCount,
		InviteMemberCount: in.InviteMemberCount,
		PayoutRestricted:  in.PayoutRestricted,
		AgentType:         in.AgentType,
		AvatarUrl:         in.AvatarUrl,
		Realname:          in.Realname,
		Telegram:          in.Telegram,
		Facebook:          in.Facebook,
		Whatsapp:          in.Whatsapp,
		Mobile:            in.Mobile,
		Nickname:          in.Nickname,
		IdDocumentNo:      in.IdDocumentNo,
		Zalo:              in.Zalo,
		Twitter:           in.Twitter,
		Line:              in.Line,
		Email:             in.Email,
	}
}

// AgentListItemFromPB 将 pb AgentListItem 转换为 HTTP 层类型
func AgentListItemFromPB(in *agentpb.AgentListItem) types.AgentListItem {
	if in == nil {
		return types.AgentListItem{}
	}
	return types.AgentListItem{
		Id:                in.Id,
		Account:           in.Account,
		Level:             in.Level,
		LevelAlias:        in.LevelAlias,
		ParentId:          in.ParentId,
		ParentAccount:     in.ParentAccount,
		TopId:             in.TopId,
		TopAccount:        in.TopAccount,
		RegisterSource:    in.RegisterSource,
		DirectMemberCount: in.DirectMemberCount,
		DirectAgentCount:  in.DirectAgentCount,
		TotalMemberCount:  in.TotalMemberCount,
		TotalAgentCount:   in.TotalAgentCount,
		ShareRate:         in.ShareRate,
		WalletBalance:     in.WalletBalance,
		TotalCommission:   in.TotalCommission,
		UnpaidCommission:  in.UnpaidCommission,
		Status:            in.Status,
		PayoutRestricted:  in.PayoutRestricted,
		Remark:            in.Remark,
		PromoLink:         in.PromoLink,
		RegisterAt:        in.RegisterAt,
		LastLoginAt:       in.LastLoginAt,
	}
}

// AgentOpLogItemFromPB 将 pb AgentOpLogItem 转换为 HTTP 层类型
func AgentOpLogItemFromPB(in *agentpb.AgentOpLogItem) types.AgentOpLogItem {
	if in == nil {
		return types.AgentOpLogItem{}
	}
	return types.AgentOpLogItem{
		Id:              in.Id,
		OpTargetId:      in.OpTargetId,
		OpTargetType:    in.OpTargetType,
		OpTargetAccount: in.OpTargetAccount,
		AdminId:         in.AdminId,
		AdminType:       in.AdminType,
		AdminAccount:    in.AdminAccount,
		Action:          in.Action,
		BeforeValue:     in.BeforeValue,
		AfterValue:      in.AfterValue,
		ClientIp:        in.ClientIp,
		LoginDevice:     in.LoginDevice,
		Udid:            in.Udid,
		OperatedAt:      in.OperatedAt,
		Result:          in.Result,
		FailReason:      in.FailReason,
	}
}

func CreateFieldsToPB(in *types.AddSubAgentReq) *agentpb.AgentCreateFields {
	if in == nil {
		return nil
	}
	f := &agentpb.AgentCreateFields{
		Account:    in.Account,
		Password:   in.Password,
		AgentType:  in.AgentType,
		ShareRate:  in.ShareRate,
		RegisterIp: in.RegisterIp,
		Remark:     in.Remark,
	}
	if in.WithdrawPassword != "" {
		f.WithdrawPassword = &in.WithdrawPassword
	}
	return f
}

func AddAgentFromPB(in *agentpb.AddAgentResp) *types.AddAgentResp {
	if in == nil {
		return &types.AddAgentResp{}
	}
	return &types.AddAgentResp{
		Id:        in.Id,
		Account:   in.Account,
		Code:      in.Code,
		ParentId:  in.ParentId,
		TopId:     in.TopId,
		Level:     in.Level,
		ShareRate: in.ShareRate,
	}
}
