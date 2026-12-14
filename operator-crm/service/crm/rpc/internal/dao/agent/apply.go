package agent

import (
	"context"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/agentapply"
	"oa.98ent.com/p9/operator-crm/ent/agentuser"
	memberPred "oa.98ent.com/p9/operator-crm/ent/member"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/ent/predicate"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

// AddAgentApply 新增代理申请（待审核）。
func (s *Service) AddAgentApply(ctx context.Context, in *agentpb.AddAgentApplyReq) (*agentpb.AgentApplyItem, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return nil, xerr.BadRequest(i18n.AgentFieldsRequired)
	}
	account := strings.TrimSpace(in.Account)
	realname := strings.TrimSpace(in.Realname)
	mobile := strings.TrimSpace(in.Mobile)
	memberCode := strings.TrimSpace(in.MemberCode)
	registerIP := ctxdata.ClientIPFromCtx(ctx)

	logx.Infof("[AddAgentApply] account=%s, realname=%s, mobile=%s, memberCode=%s, registerSource=%d, applyShareRate=%d, applyRemark=%s",
		account, realname, mobile, memberCode, in.RegisterSource, in.ApplyShareRate, in.ApplyRemark)

	if account == "" || realname == "" || mobile == "" || memberCode == "" {
		logx.Errorf("[AddAgentApply] invalid empty fields: account=%s, realname=%s, mobile=%s, memberCode=%s",
			account, realname, mobile, memberCode)
		return nil, xerr.BadRequest(i18n.AgentFieldsRequired)
	}
	if in.RegisterSource < 1 || in.RegisterSource > 4 {
		logx.Errorf("[AddAgentApply] invalid registerSource: %d", in.RegisterSource)
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	shareRate := int64(in.ApplyShareRate)
	if shareRate < 0 || shareRate > maxShareRate {
		logx.Errorf("[AddAgentApply] invalid applyShareRate: %d (max=%d)", shareRate, maxShareRate)
		return nil, xerr.BadRequest(i18n.AgentShareRateInvalid)
	}
	// 查询代理配置是否存在
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.BadRequest(i18n.AgentConfigMissing)
		}
		return nil, err
	}
	logx.Infof("[AddAgentApply] agent config: minShare=%d, maxShare=%d", cfg.GetApplyMinShareRate(), cfg.GetApplyMaxShareRate())
	if shareRate < int64(cfg.GetApplyMinShareRate()) || shareRate > int64(cfg.GetApplyMaxShareRate()) {
		logx.Errorf("[AddAgentApply] shareRate %d out of range [%d, %d]", shareRate, cfg.GetApplyMinShareRate(), cfg.GetApplyMaxShareRate())
		return nil, xerr.BadRequest(i18n.AgentShareRateInvalid)
	}
	// 查询代理账号是否存在
	exists, err := s.CheckAgentExistByAccount(ctx, account)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, xerr.BadRequest(i18n.AgentApplyAccountUsedByOther)
	}
	// 查询是否存在相同的申请
	oldApply, err := s.DB.AgentApply.Query().
		Where(
			agentapply.Or(agentapply.AccountEQ(account), agentapply.MemberCodeEQ(memberCode)),
			agentapply.AuditStatusIn(constants.AuditStatusPending, constants.AuditStatusApproved),
		).
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	if oldApply != nil {
		if oldApply.MemberCode == memberCode {
			if oldApply.AuditStatus == constants.AuditStatusPending {
				return nil, xerr.BadRequest(i18n.AgentApplyPendingExists)
			}
			return nil, xerr.BadRequest(i18n.AgentApplyMemberCodeExists)
		}
		if oldApply.Account == account {
			return nil, xerr.BadRequest(i18n.AgentApplyAccountUsedByOther)
		}
	}

	// 查询 member_id（member_id 是必需字段）
	member, err := s.DB.Member.Query().
		Where(memberPred.CodeEQ(memberCode)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			logx.Errorf("[AddAgentApply] member not found with memberCode=%s", memberCode)
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		return nil, err
	}
	memberAuth, err := s.DB.MemberAuth.Query().
		Where(memberauth.MemberIDEQ(member.ID)).
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	memberAccount := ""
	if memberAuth != nil {
		memberAccount = *memberAuth.Username
	}
	logx.Infof("[AddAgentApply] found member: id=%d, memberCode=%s", member.ID, memberCode)

	now := time.Now()

	// 验证字段长度和格式，帮助定位 ent 验证失败原因
	logx.Infof("[AddAgentApply] field validation: account(len=%d), realname(len=%d), mobile(len=%d), memberAccount(len=%d), memberCode(len=%d), registerIp(len=%d)",
		len(account), len(realname), len(mobile), len(memberAccount), len(memberCode), len(registerIP))

	c := s.DB.AgentApply.Create().
		SetAccount(account).
		SetRealname(realname).
		SetMobile(mobile).
		SetRegisterSource(int64(in.RegisterSource)).
		SetApplyShareRate(shareRate).
		SetMemberAccount(memberAccount).
		SetMemberCode(memberCode).
		SetMemberID(member.ID).
		SetAuditStatus(constants.AuditStatusPending).
		SetRegisterIP(registerIP).
		SetRegisterAt(now)
	if v := strings.TrimSpace(in.ApplyRemark); v != "" {
		c.SetApplyRemark(v)
	}

	logx.Infof("[AddAgentApply] saving to database: account=%s", account)
	row, err := c.Save(ctx)
	if err != nil {
		logx.Errorf("[AddAgentApply] save failed with error: %v, type: %T", err, err)
		if ent.IsValidationError(err) {
			logx.Errorf("[AddAgentApply] validation error details: %+v", err)
		}
		return nil, mapEntErr(err)
	}
	return toApplyItem(row), nil
}

// ListAgentApplies 分页查询代理申请。
func (s *Service) ListAgentApplies(ctx context.Context, in *agentpb.ListAgentAppliesReq) (*agentpb.ListAgentAppliesResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		in = &agentpb.ListAgentAppliesReq{}
	}

	page := max(in.Page, 1)
	pageSize := in.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	preds := make([]predicate.AgentApply, 0, 4)
	if in.AuditStatus > 0 {
		if in.AuditStatus < 1 || in.AuditStatus > 4 {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		preds = append(preds, agentapply.AuditStatusEQ(int64(in.AuditStatus)))
	}
	keyword := strings.TrimSpace(in.Account)
	if keyword != "" {
		switch in.AccountType {
		case constants.AccountTypeAgent:
			preds = append(preds, agentapply.AccountContainsFold(keyword))
		case constants.AccountTypeMember:
			preds = append(preds, agentapply.MemberAccountContainsFold(keyword))
		case 0:
			preds = append(preds, agentapply.Or(
				agentapply.AccountContainsFold(keyword),
				agentapply.MemberAccountContainsFold(keyword),
			))
		default:
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
	}
	if in.TimeStart > 0 {
		preds = append(preds, agentapply.RegisterAtGTE(time.Unix(in.TimeStart, 0)))
	}
	if in.TimeEnd > 0 {
		preds = append(preds, agentapply.RegisterAtLTE(time.Unix(in.TimeEnd, 0)))
	}

	q := s.DB.AgentApply.Query()
	if len(preds) > 0 {
		q = q.Where(preds...)
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.
		Order(agentapply.ByID(sql.OrderDesc())).
		Offset(int((page - 1) * pageSize)).
		Limit(int(pageSize)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*agentpb.AgentApplyItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toApplyItem(row))
	}
	return &agentpb.ListAgentAppliesResp{List: items, Total: int64(total)}, nil
}

// ReviewAgentApply 审批代理申请；通过时开户并返回明文密码。
func (s *Service) ReviewAgentApply(ctx context.Context, in *agentpb.ReviewAgentApplyReq) (*agentpb.ReviewAgentApplyResp, *time.Time, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, nil, err
	}
	if in == nil || in.Id <= 0 {
		return nil, nil, xerr.BadRequest(i18n.InvalidParam)
	}

	row, err := s.DB.AgentApply.Get(ctx, in.Id)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil, xerr.BadRequest(i18n.AgentApplyNotFound)
		}
		return nil, nil, err
	}
	if row.AuditStatus != constants.AuditStatusPending {
		return nil, nil, xerr.BadRequest(i18n.AgentApplyNotPending)
	}

	auditor := reviewAuditor(ctx)
	now := time.Now()

	switch in.Action {
	case constants.ReviewActionManualReject, constants.ReviewActionRiskReject:
		reason := strings.TrimSpace(in.RejectReason)
		if reason == "" {
			return nil, &now, xerr.BadRequest(i18n.AgentApplyRejectReasonRequired)
		}
		status := constants.AuditStatusManualReject
		if in.Action == constants.ReviewActionRiskReject {
			status = constants.AuditStatusRiskReject
		}
		updated, uerr := s.DB.AgentApply.UpdateOneID(row.ID).
			SetAuditStatus(status).
			SetRejectReason(reason).
			SetAuditedAt(now).
			SetAuditor(auditor).
			Save(ctx)
		if uerr != nil {
			return nil, &now, mapEntErr(uerr)
		}
		return &agentpb.ReviewAgentApplyResp{Apply: toApplyItem(updated)}, &now, nil

	case constants.ReviewActionApprove:
		cfg, cerr := s.DB.AgentConfig.Query().Only(ctx)
		if cerr != nil {
			if ent.IsNotFound(cerr) {
				return nil, nil, xerr.BadRequest(i18n.AgentConfigMissing)
			}
			return nil, nil, cerr
		}
		if cfg.CashProductionAgentID == nil || *cfg.CashProductionAgentID <= 0 {
			return nil, &now, xerr.BadRequest(i18n.AgentDesignatedAgentMissing)
		}
		parentID := *cfg.CashProductionAgentID
		parent, perr := s.FecthAgentByID(ctx, parentID, agentuser.FieldAgentType, agentuser.FieldAgentLineCode)
		if perr != nil {
			if ent.IsNotFound(perr) {
				return nil, &now, xerr.BadRequest(i18n.AgentDesignatedAgentInvalid)
			}
			return nil, &now, perr
		}

		password, perr := utils.GenRandomPassword(16)
		if perr != nil {
			return nil, &now, perr
		}
		promoCode, perr := utils.GenShortID()
		if perr != nil {
			return nil, &now, perr
		}
		mobile := row.Mobile
		realname := row.Realname
		agentCreateFields := &agentpb.AgentCreateFields{
			Account:       row.Account,
			Code:          row.Account,
			Password:      password,
			AgentType:     int32(parent.AgentType),
			AgentLineCode: parent.AgentLineCode,
			ShareRate:     int32(row.ApplyShareRate),
			PromoCode:     strings.ToUpper(promoCode),
			RegisterIp:    row.RegisterIP,
			Mobile:        &mobile,
			Realname:      &realname,
		}
		created, cerr := s.createUnderParent(ctx, agentCreateFields, parentID, row.RegisterSource, false)
		if cerr != nil {
			return nil, &now, cerr
		}
		updated, uerr := s.DB.AgentApply.UpdateOneID(row.ID).
			SetAuditStatus(constants.AuditStatusApproved).
			SetAuditedAt(now).
			SetAuditor(auditor).
			SetAgentID(created.Id).
			ClearRejectReason().
			Save(ctx)
		if uerr != nil {
			return nil, &now, mapEntErr(uerr)
		}
		return &agentpb.ReviewAgentApplyResp{
			Apply:    toApplyItem(updated),
			Password: password,
		}, &now, nil

	default:
		return nil, &now, xerr.BadRequest(i18n.InvalidParam)
	}
}

func reviewAuditor(ctx context.Context) string {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c == nil {
		return ""
	}
	if v := strings.TrimSpace(c.Username); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.UserCode); v != "" {
		return v
	}
	if c.UserID > 0 {
		return strconv.FormatInt(c.UserID, 10)
	}
	return ""
}

func toApplyItem(row *ent.AgentApply) *agentpb.AgentApplyItem {
	if row == nil {
		return nil
	}
	item := &agentpb.AgentApplyItem{
		Id:             row.ID,
		Account:        row.Account,
		Realname:       row.Realname,
		Mobile:         row.Mobile,
		RegisterSource: int32(row.RegisterSource),
		ApplyShareRate: int32(row.ApplyShareRate),
		MemberAccount:  row.MemberAccount,
		MemberCode:     row.MemberCode,
		MemberId:       row.MemberID,
		AuditStatus:    int32(row.AuditStatus),
		RegisterAt:     row.RegisterAt.Unix(),
	}
	if row.RejectReason != nil {
		item.RejectReason = *row.RejectReason
	}
	if row.ApplyRemark != nil {
		item.ApplyRemark = *row.ApplyRemark
	}
	if row.AuditedAt != nil {
		item.AuditedAt = row.AuditedAt.Unix()
	}
	if row.Auditor != nil {
		item.Auditor = *row.Auditor
	}
	if row.AgentID != nil {
		item.AgentId = *row.AgentID
	}
	return item
}
