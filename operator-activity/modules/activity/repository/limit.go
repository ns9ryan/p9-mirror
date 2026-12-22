package repository

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent/activityapplication"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
)

// CheckClaimLimit 检查领取限制(内部错误第一个参数返回false, 为满足领取条件返回true)
func (r *Repository) CheckClaimLimit(ctx context.Context, activityID int64, memberCode string) (bool, error) {
	// 检测活动是否存在
	activity, err := r.GetActivity(ctx, activityID)
	if err != nil {
		return false, err
	}

	// 有领取限制
	if len(activity.ClaimLimit) > 0 {
		var verifyResp *memberpb.GetMemberVerificationStatusResponse
		for _, limitType := range activity.ClaimLimit {
			switch limitType {
			case types.ClaimLimitTypeDeposit: // 完成充值才能领取
				depositResp, err := r.depositRpc.GetMemberDepositStat(ctx, &memberdepositorderpb.GetMemberDepositStatReq{
					MemberCode: &memberCode,
				})
				if err != nil {
					return false, err
				} else if depositResp.DepositCount <= 0 {
					return true, xerr.BadRequest(i18n.DepositClaimLimitNotMet)
				}
			case types.ClaimLimitTypeBank, types.ClaimLimitTypeSms, types.ClaimLimitTypeEmail, types.ClaimLimitTypeRealname:
				if verifyResp == nil {
					verifyResp, err = r.memberRpc.GetVerificationStatus(ctx, &memberpb.GetMemberContextRequest{
						MemberCode: memberCode,
					})
					if err != nil {
						return false, err
					}
				}
				switch limitType {
				case types.ClaimLimitTypeBank: // 完成银行卡绑定才能领取
					if !verifyResp.HasBankCard {
						return true, xerr.BadRequest(i18n.BankClaimLimitNotMet)
					}
				case types.ClaimLimitTypeSms: // 完成短信验证才能领取
					if !verifyResp.HasPhone {
						return true, xerr.BadRequest(i18n.SmsClaimLimitNotMet)
					}
				case types.ClaimLimitTypeEmail: // 完成邮箱验证才能领取
					if !verifyResp.HasEmail {
						return true, xerr.BadRequest(i18n.EmailClaimLimitNotMet)
					}
				case types.ClaimLimitTypeRealname: // 完成姓名填写才能领取
					if !verifyResp.HasRealName {
						return true, xerr.BadRequest(i18n.RealnameClaimLimitNotMet)
					}
				}
			default:
				return false, fmt.Errorf("unknown claim limit type: %d", limitType)
			}

		}
	}

	return true, nil
}

// CountApplicationsByIP 统计同活动下同申请 IP 的其他会员申请数
func (r *Repository) CountApplicationsByIP(ctx context.Context, activityID int64, ip, excludeMemberCode string) (int, error) {
	if ip == "" {
		return 0, nil
	}
	q := r.client.ActivityApplication.Query().Where(
		activityapplication.ActivityID(activityID),
		activityapplication.ApplyIPEQ(ip),
		activityapplication.ApplyIPNotNil(),
	)
	if excludeMemberCode != "" {
		q = q.Where(activityapplication.MemberCodeNEQ(excludeMemberCode))
	}
	return q.Count(ctx)
}

// CountApplicationsByFP 统计同活动下同设备指纹的其他会员申请数
func (r *Repository) CountApplicationsByFP(ctx context.Context, activityID int64, fp, excludeMemberCode string) (int, error) {
	if fp == "" {
		return 0, nil
	}
	q := r.client.ActivityApplication.Query().Where(
		activityapplication.ActivityID(activityID),
		activityapplication.ApplyFpEQ(fp),
	)
	if excludeMemberCode != "" {
		q = q.Where(activityapplication.MemberCodeNEQ(excludeMemberCode))
	}
	return q.Count(ctx)
}
