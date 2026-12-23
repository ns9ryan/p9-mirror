package finance

import (
	"context"
	"time"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/memberdepositorder"
	"oa.98ent.com/p9/operator-crm/ent/memberdepositorderaudit"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

// getDepositOrder 查询订单基础字段，不存在时返回 MemberDepositOrderNotFound。
func (s *Service) getDepositOrder(ctx context.Context, orderID int64, fields ...string) (*ent.MemberDepositOrder, error) {
	q := s.DB.MemberDepositOrder.Query().Where(memberdepositorder.IDEQ(orderID))
	var row *ent.MemberDepositOrder
	var err error
	if len(fields) > 0 {
		row, err = q.Select(fields...).Only(ctx)
	} else {
		row, err = q.Only(ctx)
	}
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.BadRequest(i18n.AgentDepositOrderNotFound)
		}
		return nil, mapEntErr(err)
	}
	return row, nil
}

// DepositOrderBrief 订单审核状态摘要，供审计 before 快照使用。
type DepositOrderBrief struct {
	Status             int32
	ReviewerId         int64
	WalletCreditStatus int32
	OrderNo            string
}

// GetMemberDepositOrderBrief 查询订单当前状态与审核人（不做状态校验）。
func (s *Service) GetMemberDepositOrderBrief(ctx context.Context, orderID int64) (*DepositOrderBrief, error) {
	if orderID <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	row, err := s.getDepositOrder(ctx, orderID,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
		memberdepositorder.FieldWalletCreditStatus,
		memberdepositorder.FieldOrderNo,
	)
	if err != nil {
		return nil, err
	}
	return &DepositOrderBrief{
		Status:             int32(row.Status),
		ReviewerId:         row.ReviewerID,
		WalletCreditStatus: int32(row.WalletCreditStatus),
		OrderNo:            row.OrderNo,
	}, nil
}

// ClaimMemberDepositOrder 领取审核。
// 乐观并发：WHERE id=:id AND status IN(11,12) AND reviewer_id=0，影响行数=0 时报具体原因。
func (s *Service) ClaimMemberDepositOrder(ctx context.Context, orderID int64) (*memberdepositorderpb.ClaimMemberDepositOrderResp, error) {
	ctx, uid, utype, err := requireUID(ctx)
	if err != nil {
		return nil, err
	}
	if orderID <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 先查订单，确认存在并获取当前状态
	row, err := s.getDepositOrder(ctx, orderID,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
	)
	if err != nil {
		return nil, err
	}
	if row.Status != constants.DepositOrderStatusPending1st && row.Status != constants.DepositOrderStatusPending2nd {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimable)
	}
	if row.ReviewerID != 0 {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderAlreadyClaimed)
	}

	now := time.Now()
	n, err := s.DB.MemberDepositOrder.Update().
		Where(
			memberdepositorder.IDEQ(orderID),
			memberdepositorder.StatusIn(constants.DepositOrderStatusPending1st, constants.DepositOrderStatusPending2nd),
			memberdepositorder.ReviewerIDEQ(0),
		).
		SetReviewerID(uid).
		SetReviewerUtype(utype).
		SetClaimedAt(now).
		SetUpdaterID(uid).
		SetUpdaterType(utype).
		Save(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}
	if n == 0 {
		// 预检通过但更新失败，说明被并发抢占
		return nil, xerr.BadRequest(i18n.AgentDepositOrderAlreadyClaimed)
	}

	return &memberdepositorderpb.ClaimMemberDepositOrderResp{
		OrderId:    orderID,
		Status:     int32(row.Status),
		ReviewerId: uid,
	}, nil
}

// ReleaseMemberDepositOrder 释放审核。
// 普通用户：仅已领取状态下、且自己是领取人才可释放。
// 超级管理员：在已领取状态下可强制释放他人领取的订单。
func (s *Service) ReleaseMemberDepositOrder(ctx context.Context, orderID int64) (*memberdepositorderpb.ReleaseMemberDepositOrderResp, error) {
	ctx, claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if orderID <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	uid, utype := claimsOperatorIDs(ctx)

	// 先查订单，确认存在并校验状态和领取人
	row, err := s.getDepositOrder(ctx, orderID,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
	)
	if err != nil {
		return nil, err
	}
	// 释放只能在已领取状态（待一审/待二审）下操作，冻结状态不允许
	if row.Status != constants.DepositOrderStatusPending1st && row.Status != constants.DepositOrderStatusPending2nd {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimable)
	}
	// 非领取人时：超级管理员可强制释放，普通用户报错
	if row.ReviewerID != uid && !isSuperAdmin(claims) {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimer)
	}

	_, err = s.DB.MemberDepositOrder.Update().
		Where(memberdepositorder.IDEQ(orderID)).
		SetReviewerID(0).
		SetReviewerUtype(0).
		ClearClaimedAt().
		SetUpdaterID(uid).
		SetUpdaterType(utype).
		Save(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}

	return &memberdepositorderpb.ReleaseMemberDepositOrderResp{
		OrderId:    orderID,
		Status:     int32(row.Status),
		ReviewerId: 0,
	}, nil
}

// ApproveMemberDepositOrder 审核通过（事务内：写 audit 记录 + 更新订单状态）。
func (s *Service) ApproveMemberDepositOrder(ctx context.Context, in *memberdepositorderpb.ApproveMemberDepositOrderReq) (*memberdepositorderpb.ApproveMemberDepositOrderResp, error) {
	// 保留完整 claims 以访问 ClientIP
	ctx, claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	uid, utype := claimsOperatorIDs(ctx)

	// 先查订单，确认存在并校验领取人
	preRow, err := s.getDepositOrder(ctx, in.OrderId,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
		memberdepositorder.FieldAuditStages,
		memberdepositorder.FieldMemberID,
		memberdepositorder.FieldDepositAmount,
		memberdepositorder.FieldOrderNo,
		memberdepositorder.FieldSiteCurrency,
		memberdepositorder.FieldActualReceivedAmount,
	)
	if err != nil {
		return nil, err
	}
	if preRow.ReviewerID != uid {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimer)
	}
	if preRow.Status != constants.DepositOrderStatusPending1st && preRow.Status != constants.DepositOrderStatusPending2nd {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimable)
	}

	stage := int8(1)
	if preRow.Status == constants.DepositOrderStatusPending2nd {
		stage = 2
	}

	var newStatus int8
	var auditAt time.Time
	err = dao.WithTx(ctx, s.DB, func(tx *ent.Tx) error {
		auditAt = time.Now()
		now := auditAt
		auditCreate := tx.MemberDepositOrderAudit.Create().
			SetOrderID(in.OrderId).
			SetAction(constants.AuditActionApprove).
			SetStage(stage).
			SetAuditUID(uid).
			SetAuditUtype(utype).
			SetAuditAt(now)
		if claims.ClientIP != "" {
			auditCreate = auditCreate.SetAuditIP(claims.ClientIP)
		}
		if in.AuditNotes != nil && *in.AuditNotes != "" {
			auditCreate = auditCreate.SetAuditNotes(*in.AuditNotes)
		}
		if name := reviewAuditor(ctx); name != "" {
			auditCreate = auditCreate.SetAuditUsername(name)
		}
		if _, terr := auditCreate.Save(ctx); terr != nil {
			return mapEntErr(terr)
		}

		if preRow.AuditStages == 2 && stage == 1 {
			newStatus = constants.DepositOrderStatusPending2nd
		} else {
			newStatus = constants.DepositOrderStatusApproved
		}

		upd := tx.MemberDepositOrder.Update().
			Where(memberdepositorder.IDEQ(in.OrderId)).
			SetStatus(newStatus).
			SetReviewerID(0).
			SetReviewerUtype(0).
			ClearClaimedAt().
			SetUpdaterID(uid).
			SetUpdaterType(utype)
		// 仅最终通过（status=4）时写入 final_audited_at
		if newStatus == constants.DepositOrderStatusApproved {
			upd = upd.SetFinalAuditedAt(auditAt)
		}
		_, terr := upd.Save(ctx)
		return mapEntErr(terr)
	})
	if err != nil {
		return nil, err
	}
	return &memberdepositorderpb.ApproveMemberDepositOrderResp{
		OrderId:              in.OrderId,
		Status:               int32(newStatus),
		MemberId:             preRow.MemberID,
		DepositAmount:        preRow.DepositAmount,
		ApprovedAt:           auditAt.Unix(),
		OrderNo:              preRow.OrderNo,
		SiteCurrency:         preRow.SiteCurrency,
		ActualReceivedAmount: preRow.ActualReceivedAmount,
	}, nil
}

// RejectMemberDepositOrder 审核拒绝（拒绝原因必填，事务内写 audit 记录 + 更新状态）。
func (s *Service) RejectMemberDepositOrder(ctx context.Context, in *memberdepositorderpb.RejectMemberDepositOrderReq) (*memberdepositorderpb.RejectMemberDepositOrderResp, error) {
	// 保留完整 claims 以访问 ClientIP
	ctx, claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.AuditNotes == "" {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderRejectNotesRequired)
	}

	uid, utype := claimsOperatorIDs(ctx)

	// 先查订单，确认存在并校验领取人
	preRow, err := s.getDepositOrder(ctx, in.OrderId,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
	)
	if err != nil {
		return nil, err
	}
	if preRow.ReviewerID != uid {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimer)
	}
	if preRow.Status != constants.DepositOrderStatusPending1st && preRow.Status != constants.DepositOrderStatusPending2nd {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimable)
	}

	stage := int8(1)
	if preRow.Status == constants.DepositOrderStatusPending2nd {
		stage = 2
	}

	const rejectedStatus = int8(5)
	err = dao.WithTx(ctx, s.DB, func(tx *ent.Tx) error {
		now := time.Now()
		auditCreate := tx.MemberDepositOrderAudit.Create().
			SetOrderID(in.OrderId).
			SetAction(constants.AuditActionReject).
			SetStage(stage).
			SetAuditUID(uid).
			SetAuditUtype(utype).
			SetAuditAt(now).
			SetAuditNotes(in.AuditNotes)
		if claims.ClientIP != "" {
			auditCreate = auditCreate.SetAuditIP(claims.ClientIP)
		}
		if name := reviewAuditor(ctx); name != "" {
			auditCreate = auditCreate.SetAuditUsername(name)
		}
		if _, terr := auditCreate.Save(ctx); terr != nil {
			return mapEntErr(terr)
		}

		rejectAt := time.Now()
		_, terr := tx.MemberDepositOrder.Update().
			Where(memberdepositorder.IDEQ(in.OrderId)).
			SetStatus(rejectedStatus).
			SetFinalAuditedAt(rejectAt).
			SetReviewerID(0).
			SetReviewerUtype(0).
			ClearClaimedAt().
			SetUpdaterID(uid).
			SetUpdaterType(utype).
			Save(ctx)
		return mapEntErr(terr)
	})
	if err != nil {
		return nil, err
	}
	return &memberdepositorderpb.RejectMemberDepositOrderResp{
		OrderId: in.OrderId,
		Status:  int32(rejectedStatus),
	}, nil
}

// FreezeMemberDepositOrder 冻结订单（仅已领取状态下、领取人可操作，冻结后保留 reviewer_id）。
func (s *Service) FreezeMemberDepositOrder(ctx context.Context, in *memberdepositorderpb.FreezeMemberDepositOrderReq) (*memberdepositorderpb.FreezeMemberDepositOrderResp, error) {
	ctx, claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	uid, utype := claimsOperatorIDs(ctx)

	// 先查订单，确认存在并校验领取人
	preRow, err := s.getDepositOrder(ctx, in.OrderId,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldReviewerID,
	)
	if err != nil {
		return nil, err
	}
	if preRow.ReviewerID != uid {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimer)
	}
	if preRow.Status != constants.DepositOrderStatusPending1st && preRow.Status != constants.DepositOrderStatusPending2nd {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimable)
	}

	err = dao.WithTx(ctx, s.DB, func(tx *ent.Tx) error {
		now := time.Now()
		auditCreate := tx.MemberDepositOrderAudit.Create().
			SetOrderID(in.OrderId).
			SetAction(constants.AuditActionFreeze).
			SetStage(0).
			SetAuditUID(uid).
			SetAuditUtype(utype).
			SetAuditAt(now)
		if claims.ClientIP != "" {
			auditCreate = auditCreate.SetAuditIP(claims.ClientIP)
		}
		if in.FreezeNotes != nil && *in.FreezeNotes != "" {
			auditCreate = auditCreate.SetAuditNotes(*in.FreezeNotes)
		}
		if _, terr := auditCreate.Save(ctx); terr != nil {
			return mapEntErr(terr)
		}

		// reviewer_id / reviewer_utype / claimed_at 保持不变，仅原领取人可解冻
		_, terr := tx.MemberDepositOrder.Update().
			Where(memberdepositorder.IDEQ(in.OrderId)).
			SetStatus(constants.DepositOrderStatusFrozen).
			SetUpdaterID(uid).
			SetUpdaterType(utype).
			Save(ctx)
		return mapEntErr(terr)
	})
	if err != nil {
		return nil, err
	}
	return &memberdepositorderpb.FreezeMemberDepositOrderResp{
		OrderId: in.OrderId,
		Status:  int32(constants.DepositOrderStatusFrozen),
	}, nil
}

// UnfreezeMemberDepositOrder 解冻订单（仅原领取人可操作，解冻后 reviewer_id 保持不变）。
// 目标状态由 audit 记录推断：存在 stage=1 通过记录且 audit_stages=2 → 恢复 12，否则 → 11。
func (s *Service) UnfreezeMemberDepositOrder(ctx context.Context, in *memberdepositorderpb.UnfreezeMemberDepositOrderReq) (*memberdepositorderpb.UnfreezeMemberDepositOrderResp, error) {
	ctx, claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	uid, utype := claimsOperatorIDs(ctx)

	// 先查订单，确认存在且处于冻结状态，同时取 reviewer_id 校验领取人
	preRow, err := s.getDepositOrder(ctx, in.OrderId,
		memberdepositorder.FieldStatus,
		memberdepositorder.FieldAuditStages,
		memberdepositorder.FieldReviewerID,
	)
	if err != nil {
		return nil, err
	}
	if preRow.Status != constants.DepositOrderStatusFrozen {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotFrozen)
	}
	// 仅原领取人可解冻
	if preRow.ReviewerID != uid {
		return nil, xerr.BadRequest(i18n.AgentDepositOrderNotClaimer)
	}

	var newStatus int8
	err = dao.WithTx(ctx, s.DB, func(tx *ent.Tx) error {
		// 查该订单 stage=1 的通过记录是否存在（action=approve）
		stage1Approved, terr := tx.MemberDepositOrderAudit.Query().
			Where(
				memberdepositorderaudit.OrderIDEQ(in.OrderId),
				memberdepositorderaudit.ActionEQ(constants.AuditActionApprove),
				memberdepositorderaudit.StageEQ(1),
			).
			Exist(ctx)
		if terr != nil {
			return mapEntErr(terr)
		}

		// 推断目标状态
		if preRow.AuditStages == 2 && stage1Approved {
			newStatus = constants.DepositOrderStatusPending2nd // 12
		} else {
			newStatus = constants.DepositOrderStatusPending1st // 11
		}

		// 写 audit 记录（action=unfreeze, stage=0）
		now := time.Now()
		auditCreate := tx.MemberDepositOrderAudit.Create().
			SetOrderID(in.OrderId).
			SetAction(constants.AuditActionUnfreeze).
			SetStage(0).
			SetAuditUID(uid).
			SetAuditUtype(utype).
			SetAuditAt(now)
		if claims.ClientIP != "" {
			auditCreate = auditCreate.SetAuditIP(claims.ClientIP)
		}
		if in.UnfreezeNotes != nil && *in.UnfreezeNotes != "" {
			auditCreate = auditCreate.SetAuditNotes(*in.UnfreezeNotes)
		}
		if _, terr := auditCreate.Save(ctx); terr != nil {
			return mapEntErr(terr)
		}

		// reviewer_id / reviewer_utype / claimed_at 保持不变，解冻后订单仍归原领取人
		_, terr = tx.MemberDepositOrder.Update().
			Where(memberdepositorder.IDEQ(in.OrderId)).
			SetStatus(newStatus).
			SetUpdaterID(uid).
			SetUpdaterType(utype).
			Save(ctx)
		return mapEntErr(terr)
	})
	if err != nil {
		return nil, err
	}
	return &memberdepositorderpb.UnfreezeMemberDepositOrderResp{
		OrderId: in.OrderId,
		Status:  int32(newStatus),
	}, nil
}
