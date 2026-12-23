package member

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/agentuser"
	entmember "oa.98ent.com/p9/operator-crm/ent/member"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/ent/memberautolevel"
	"oa.98ent.com/p9/operator-crm/ent/memberfixedlevel"
	"oa.98ent.com/p9/operator-crm/ent/memberfixedlevelassignment"
	"oa.98ent.com/p9/operator-crm/ent/memberprofile"
	"oa.98ent.com/p9/operator-crm/ent/memberstats"
	"oa.98ent.com/p9/operator-crm/ent/memberviplevel"
)

// GetDetail 查询会员详情及关联信息
func (s *Service) GetDetail(ctx context.Context, memberID int64) (*ent.Member, error) {
	query := s.db.Member.Query().
		Where(entmember.IDEQ(memberID))

	// ==================== 关联信息 ====================

	// 加载所属分层代理, 用于显示代理账号和线路
	query.WithAgent(func(q *ent.AgentUserQuery) {
		q.Select(
			agentuser.FieldID,            // 代理ID
			agentuser.FieldAccount,       // 登录账号, 保留原始大小写
			agentuser.FieldAgentLineCode, // 代理子线路编码
		)
	})

	// 加载会员认证信息, 仅读取登录账号
	query.WithAuth(func(q *ent.MemberAuthQuery) {
		q.Select(
			memberauth.FieldID,       // 认证记录ID
			memberauth.FieldMemberID, // 所属会员ID
			memberauth.FieldUsername, // 会员登录账号
		)
	})

	// 加载会员个人资料, 不读取敏感资料密文
	query.WithProfile(func(q *ent.MemberProfileQuery) {
		q.Select(
			memberprofile.FieldID,            // 个人资料ID
			memberprofile.FieldMemberID,      // 所属会员ID
			memberprofile.FieldAvatarID,      // 会员头像URL, 使用系统预设资源
			memberprofile.FieldAvatarFrameID, // 会员头像框URL, 使用系统预设资源
			memberprofile.FieldNickname,      // 会员昵称
			memberprofile.FieldBirthday,      // 会员生日
			memberprofile.FieldGender,        // 性别: 0未设置, 1男, 2女, 3保密
			memberprofile.FieldRegionCode,    // 会员国家或地区编码
			memberprofile.FieldRemark,        // 后台会员备注
		)
	})

	// ==================== 等级与统计 ====================

	// 加载会员自动层级
	query.WithAutoLevel(func(q *ent.MemberAutoLevelQuery) {
		q.Select(
			memberautolevel.FieldName, // 自动层级名称
		)
	})

	// 加载会员VIP等级
	query.WithVipLevel(func(q *ent.MemberVipLevelQuery) {
		q.Select(
			memberviplevel.FieldLevel, // VIP等级编号
		)
	})

	// 加载会员固定层级及分配信息
	query.WithFixedLevelAssignments(func(q *ent.MemberFixedLevelAssignmentQuery) {
		q.Select(
			memberfixedlevelassignment.FieldFixedLevelID, // 固定层级ID
		)

		q.WithFixedLevel(func(q *ent.MemberFixedLevelQuery) {
			q.Select(
				memberfixedlevel.FieldName, // 固定层级名称
			)
		})
	})

	// 加载会员累计及当前周期统计, 允许统计记录不存在
	query.WithStats(func(q *ent.MemberStatsQuery) {
		q.Select(
			memberstats.FieldTotalDeposit,         // 累计充值金额
			memberstats.FieldTotalDepositCount,    // 累计充值成功次数
			memberstats.FieldTotalWithdrawal,      // 累计提现金额
			memberstats.FieldTotalWithdrawalCount, // 累计提现成功次数
			memberstats.FieldTotalBet,             // 累计投注金额
			memberstats.FieldTotalValidBet,        // 累计有效投注金额
			memberstats.FieldTotalWater,           // 累计洗码量
			memberstats.FieldTotalWinLoss,         // 累计会员净输赢金额
			memberstats.FieldLastDeposit,          // 当前结算周期充值金额
			memberstats.FieldLastWithdrawal,       // 当前结算周期提现金额
			memberstats.FieldLastBet,              // 当前结算周期投注金额
			memberstats.FieldLastValidBet,         // 当前结算周期有效投注金额
			memberstats.FieldLastWater,            // 当前结算周期洗码量
			memberstats.FieldLastWinLoss,          // 当前结算周期会员净输赢金额
			memberstats.FieldPeriodStartedAt,      // 当前结算周期开始时间
		)
	})

	m, err := query.Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询会员详情失败: %w", err)
	}
	// 范围校验：代理身份调用时，会员必须属于该代理
	if scopeID := agentScopeFromCtx(ctx); scopeID > 0 && m.AgentID != scopeID {
		return nil, xerr.NotFound("common.notFound")
	}
	return m, nil
}

// GetMemberGlobalID 通过 memberID 查询会员的全局唯一标识
func (s *Service) GetMemberGlobalID(ctx context.Context, operatorCode string, memberID int64) (string, error) {
	m, err := s.db.Member.Query().
		Where(entmember.IDEQ(memberID)).
		Where(entmember.OperatorCodeEQ(operatorCode)).
		Select(entmember.FieldGlobalID).
		Only(ctx)
	if err != nil {
		return "", fmt.Errorf("查询会员全局ID失败: member_id=%d, err=%w", memberID, err)
	}

	return m.GlobalID.String(), nil
}

// GetMemberGlobalIDAndCode 通过 memberID 一次查询同时返回会员全局唯一标识和会员编码。
func (s *Service) GetMemberGlobalIDAndCode(ctx context.Context, operatorCode string, memberID int64) (globalID string, code string, err error) {
	m, err := s.db.Member.Query().
		Where(entmember.IDEQ(memberID)).
		Where(entmember.OperatorCodeEQ(operatorCode)).
		Select(entmember.FieldGlobalID, entmember.FieldCode).
		Only(ctx)
	if err != nil {
		return "", "", fmt.Errorf("查询会员全局ID和编码失败: member_id=%d, err=%w", memberID, err)
	}
	return m.GlobalID.String(), m.Code, nil
}

// 通过 memberID 查询会员，校验会员存在且属于当前厅
func (s *Service) GetMemberByID(ctx context.Context, operatorCode string, memberID int64) (*ent.Member, error) {
	m, err := s.db.Member.Query().
		Where(entmember.IDEQ(memberID)).
		Where(entmember.OperatorCodeEQ(operatorCode)).
		Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询会员失败: member_id=%d, err=%w", memberID, err)
	}

	return m, nil
}

// 通过 memberCode 查询会员详情
func (s *Service) GetMemberByCode(ctx context.Context, operatorCode string, memberCode string) (*ent.Member, error) {
	m, err := s.db.Member.Query().
		Where(entmember.CodeEQ(memberCode)).
		Where(entmember.OperatorCodeEQ(operatorCode)).
		Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询会员详情失败: member_code=%s, err=%w", memberCode, err)
	}

	return m, nil
}
