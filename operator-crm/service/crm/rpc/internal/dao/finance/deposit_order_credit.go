package finance

import (
	"context"
	"time"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/memberdepositorder"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
)

// ConfirmCreditedData 存款入账确认结果，供 Logic 层投递 Kafka 事件使用。
type ConfirmCreditedData struct {
	OrderID              int64
	MemberID             int64
	OrderNo              string
	DepositAmount        int64
	ActualReceivedAmount int64
	SiteCurrency         string
	// AlreadyCredited 为 true 表示幂等命中（入账状态已为 1），无需重复投递事件。
	AlreadyCredited bool
}

// ConfirmDepositCredited 将指定订单的 wallet_credit_status 置为 1（入账成功）。
//
// 执行逻辑：
//  1. 以 order_id + operator_code 查询订单，校验 status=4
//  2. 若 wallet_credit_status 已为 1，幂等返回（AlreadyCredited=true）
//  3. 更新 wallet_credit_status=1，wallet_credited_at=now()
//  4. 返回订单关键字段供调用方异步投递 Kafka 事件
func (s *Service) ConfirmDepositCredited(ctx context.Context, orderID int64) (*ConfirmCreditedData, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if orderID <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	row, err := s.DB.MemberDepositOrder.Query().
		Where(memberdepositorder.IDEQ(orderID)).
		Select(
			memberdepositorder.FieldID,
			memberdepositorder.FieldStatus,
			memberdepositorder.FieldWalletCreditStatus,
			memberdepositorder.FieldMemberID,
			memberdepositorder.FieldOrderNo,
			memberdepositorder.FieldDepositAmount,
			memberdepositorder.FieldActualReceivedAmount,
			memberdepositorder.FieldSiteCurrency,
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.NotFound(i18n.AgentDepositOrderNotFound)
		}
		return nil, mapEntErr(err)
	}

	if row.Status != int8(constants.DepositOrderStatusApproved) {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	data := &ConfirmCreditedData{
		OrderID:              row.ID,
		MemberID:             row.MemberID,
		OrderNo:              row.OrderNo,
		DepositAmount:        row.DepositAmount,
		ActualReceivedAmount: row.ActualReceivedAmount,
		SiteCurrency:         row.SiteCurrency,
	}

	// 幂等：已入账则直接返回，不重复写库
	if row.WalletCreditStatus == constants.DepositOrderWalletCreditSuccess {
		data.AlreadyCredited = true
		return data, nil
	}

	now := time.Now()
	_, err = s.DB.MemberDepositOrder.UpdateOneID(orderID).
		SetWalletCreditStatus(constants.DepositOrderWalletCreditSuccess).
		SetWalletCreditedAt(now).
		Save(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}

	return data, nil
}
