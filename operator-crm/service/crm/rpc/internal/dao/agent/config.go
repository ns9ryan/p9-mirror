package agent

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

// IsDesignatedAgent 判断代理是否被指定为生产、Demo、测试、信用Demo、信用测试代理。
func (s *Service) IsDesignatedAgent(ctx context.Context, agentID int64) (bool, error) {
	cfg, err := s.DB.AgentConfig.Query().Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	ids := []*int64{
		cfg.CashProductionAgentID,
		cfg.CashDemoAgentID,
		cfg.CashTestAgentID,
		cfg.CreditDemoAgentID,
		cfg.CreditTestAgentID,
	}
	for _, id := range ids {
		if id != nil && *id == agentID {
			return true, nil
		}
	}
	return false, nil
}

// GetConfig 读取当前租户代理配置；无配置时返回全 0。
func (s *Service) GetConfig(ctx context.Context) (*agentpb.AgentConfigResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.DB.AgentConfig.Query().Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return &agentpb.AgentConfigResp{}, nil
		}
		return nil, err
	}
	return toConfigResp(row), nil
}

// UpdateConfig upsert 当前租户代理配置。
func (s *Service) UpdateConfig(ctx context.Context, in *agentpb.UpdateAgentConfigReq) (*agentpb.AgentConfigResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	maxRate := int64(in.MaxShareRate)
	minApply := int64(in.ApplyMinShareRate)
	maxApply := int64(in.ApplyMaxShareRate)
	if maxRate < 0 || maxRate > maxShareRate ||
		minApply < 0 || minApply > maxShareRate ||
		maxApply < 0 || maxApply > maxShareRate {
		return nil, xerr.BadRequest(i18n.AgentShareRateInvalid)
	}
	if minApply > maxApply || maxApply > maxRate {
		return nil, xerr.BadRequest(i18n.AgentShareRateOrderInvalid)
	}
	if in.CashMaxMemberCount < 0 || in.CashMaxAgentPerIp < 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	for _, id := range []int64{
		in.CashProductionAgentId,
		in.CashDemoAgentId,
		in.CashTestAgentId,
		in.CreditDemoAgentId,
		in.CreditTestAgentId,
	} {
		if id == 0 {
			continue
		}
		// 检查代理用户ID是否存在
		ok, err := s.CheckAgentExistByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, xerr.BadRequest(i18n.AgentDesignatedAgentInvalid)
		}
	}

	var previous, row *ent.AgentConfig
	err = dao.WithTx(ctx, s.DB, func(tx *ent.Tx) error {
		existing, qerr := tx.AgentConfig.Query().Only(ctx)
		switch {
		case qerr == nil:
			previous = existing
			upd := tx.AgentConfig.UpdateOneID(existing.ID).
				SetMaxShareRate(maxRate).
				SetApplyMinShareRate(minApply).
				SetApplyMaxShareRate(maxApply).
				SetCashMaxMemberCount(in.CashMaxMemberCount).
				SetCashMaxAgentPerIP(in.CashMaxAgentPerIp)
			applyOptionalAgentID(upd.SetCashProductionAgentID, upd.ClearCashProductionAgentID, in.CashProductionAgentId)
			applyOptionalAgentID(upd.SetCashDemoAgentID, upd.ClearCashDemoAgentID, in.CashDemoAgentId)
			applyOptionalAgentID(upd.SetCashTestAgentID, upd.ClearCashTestAgentID, in.CashTestAgentId)
			applyOptionalAgentID(upd.SetCreditDemoAgentID, upd.ClearCreditDemoAgentID, in.CreditDemoAgentId)
			applyOptionalAgentID(upd.SetCreditTestAgentID, upd.ClearCreditTestAgentID, in.CreditTestAgentId)
			row, qerr = upd.Save(ctx)
			return mapEntErr(qerr)
		case ent.IsNotFound(qerr):
			c := tx.AgentConfig.Create().
				SetMaxShareRate(maxRate).
				SetApplyMinShareRate(minApply).
				SetApplyMaxShareRate(maxApply).
				SetCashMaxMemberCount(in.CashMaxMemberCount).
				SetCashMaxAgentPerIP(in.CashMaxAgentPerIp)
			if in.CashProductionAgentId > 0 {
				c.SetCashProductionAgentID(in.CashProductionAgentId)
			}
			if in.CashDemoAgentId > 0 {
				c.SetCashDemoAgentID(in.CashDemoAgentId)
			}
			if in.CashTestAgentId > 0 {
				c.SetCashTestAgentID(in.CashTestAgentId)
			}
			if in.CreditDemoAgentId > 0 {
				c.SetCreditDemoAgentID(in.CreditDemoAgentId)
			}
			if in.CreditTestAgentId > 0 {
				c.SetCreditTestAgentID(in.CreditTestAgentId)
			}
			row, qerr = c.Save(ctx)
			return mapEntErr(qerr)
		default:
			return qerr
		}
	})
	if err != nil {
		return nil, err
	}
	response := toConfigResp(row)
	if snapshots, _ := ctx.Value(auditSnapshotsKey{}).(*AuditSnapshots); snapshots != nil {
		if previous != nil {
			snapshots.Before = agentConfigAuditFields(toConfigResp(previous))
		}
		snapshots.After = agentConfigAuditFields(response)
	}
	return response, nil
}

func agentConfigAuditFields(config *agentpb.AgentConfigResp) map[string]any {
	return map[string]any{
		"maxShareRate":          config.GetMaxShareRate(),
		"applyMinShareRate":     config.GetApplyMinShareRate(),
		"applyMaxShareRate":     config.GetApplyMaxShareRate(),
		"cashMaxMemberCount":    config.GetCashMaxMemberCount(),
		"cashMaxAgentPerIp":     config.GetCashMaxAgentPerIp(),
		"cashProductionAgentId": strconv.FormatInt(config.GetCashProductionAgentId(), 10),
		"cashDemoAgentId":       strconv.FormatInt(config.GetCashDemoAgentId(), 10),
		"cashTestAgentId":       strconv.FormatInt(config.GetCashTestAgentId(), 10),
		"creditDemoAgentId":     strconv.FormatInt(config.GetCreditDemoAgentId(), 10),
		"creditTestAgentId":     strconv.FormatInt(config.GetCreditTestAgentId(), 10),
	}
}

func applyOptionalAgentID(set func(int64) *ent.AgentConfigUpdateOne, clear func() *ent.AgentConfigUpdateOne, id int64) {
	if id > 0 {
		set(id)
		return
	}
	clear()
}

func toConfigResp(row *ent.AgentConfig) *agentpb.AgentConfigResp {
	resp := &agentpb.AgentConfigResp{
		Id:                 row.ID,
		MaxShareRate:       int32(row.MaxShareRate),
		ApplyMinShareRate:  int32(row.ApplyMinShareRate),
		ApplyMaxShareRate:  int32(row.ApplyMaxShareRate),
		CashMaxMemberCount: row.CashMaxMemberCount,
		CashMaxAgentPerIp:  row.CashMaxAgentPerIP,
	}
	if row.CashProductionAgentID != nil {
		resp.CashProductionAgentId = *row.CashProductionAgentID
	}
	if row.CashDemoAgentID != nil {
		resp.CashDemoAgentId = *row.CashDemoAgentID
	}
	if row.CashTestAgentID != nil {
		resp.CashTestAgentId = *row.CashTestAgentID
	}
	if row.CreditDemoAgentID != nil {
		resp.CreditDemoAgentId = *row.CreditDemoAgentID
	}
	if row.CreditTestAgentID != nil {
		resp.CreditTestAgentId = *row.CreditTestAgentID
	}
	return resp
}
