package dao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-wallet/ent"
	"oa.98ent.com/p9/operator-wallet/ent/memberwalletledger"
)

// ErrInvalidLedgerQuery 会员资金流水查询参数无效
var ErrInvalidLedgerQuery = errors.New("member wallet ledger: invalid query parameters")

// 流水排序字段
const (
	ledgerSortByCreatedAt    int32 = iota // 按创建时间排序
	ledgerSortByChangeAmount              // 按变动金额排序
)

const (
	ledgerSortOrderDefault int32 = iota // 默认排序(降序)
	ledgerSortOrderAsc                  // 升序
	ledgerSortOrderDesc                 // 降序
)

// MemberWalletLedger 会员资金流水数据访问
type MemberWalletLedger struct {
	db *ent.Client // Ent数据库客户端
}

// CreateLedgerParams 创建资金流水参数
type CreateLedgerParams struct {
	GlobalID uuid.UUID // 流水全局唯一标识
	WalletID int64     // 所属钱包ID
	MemberID int64     // CRM会员ID

	// 余额变动
	BalanceType   int64 // 余额类型, 具体枚举见 enum.BalanceType
	ChangeAmount  int64 // 变动金额
	BalanceBefore int64 // 变动前余额
	BalanceAfter  int64 // 变动后余额

	// 操作与业务来源
	OperationID    uuid.UUID // 钱包操作唯一标识
	BusinessType   int64     // 一级业务类型, 具体枚举见 enum.BusinessType
	BusinessAction int64     // 具体操作类型, 具体枚举见 enum.BusinessAction
	BusinessNo     string    // 原始业务单号

	CreatedAt time.Time // 资金事件生成时间
}

// ListLedgersParams 会员资金流水查询参数
type ListLedgersParams struct {
	WalletID       int64     // 钱包ID, 0表示不限制
	BalanceType    int64     // 余额类型, 0表示不限制
	BusinessType   int64     // 一级业务类型, 0表示不限制
	BusinessAction int64     // 具体操作类型, 0表示不限制
	BusinessNo     string    // 原始业务单号
	OperationID    uuid.UUID // 钱包操作唯一标识, uuid.Nil表示不限制

	CreatedFrom   *time.Time // 开始时间, 包含
	CreatedBefore *time.Time // 结束时间, 不包含

	Page      int64 // 当前页码, 从1开始
	PageSize  int64 // 每页数量, 最大100
	SortBy    int32 // 排序字段
	SortOrder int32 // 排序方向
}

// List 根据筛选条件分页查询当前厅资金流水
func (d *MemberWalletLedger) List(ctx context.Context, in ListLedgersParams) ([]*ent.MemberWalletLedger, int64, error) {
	if in.WalletID < 0 ||
		in.BalanceType < 0 ||
		in.BusinessType < 0 ||
		in.BusinessAction < 0 ||
		in.Page < 1 ||
		in.PageSize < 1 ||
		in.PageSize > 100 {
		return nil, 0, ErrInvalidLedgerQuery
	}

	if in.BusinessNo != "" && in.BusinessType == 0 {
		return nil, 0, fmt.Errorf("%w: business_type is required with business_no", ErrInvalidLedgerQuery)
	}

	if in.BusinessAction > 0 && in.BusinessType == 0 {
		return nil, 0, fmt.Errorf("%w: business_type is required with business_action", ErrInvalidLedgerQuery)
	}

	if in.CreatedFrom != nil && in.CreatedBefore != nil &&
		!in.CreatedFrom.Before(*in.CreatedBefore) {
		return nil, 0, fmt.Errorf("%w: invalid time range", ErrInvalidLedgerQuery)
	}

	if in.SortBy != ledgerSortByCreatedAt && in.SortBy != ledgerSortByChangeAmount {
		return nil, 0, ErrInvalidLedgerQuery
	}

	if in.SortOrder != ledgerSortOrderDefault && in.SortOrder != ledgerSortOrderAsc && in.SortOrder != ledgerSortOrderDesc {
		return nil, 0, ErrInvalidLedgerQuery
	}

	// 检查分页偏移量, 防止整数溢出
	maxInt64 := int64(^uint64(0) >> 1)
	if in.Page-1 > maxInt64/in.PageSize {
		return nil, 0, ErrInvalidLedgerQuery
	}

	offset := (in.Page - 1) * in.PageSize
	maxInt := int64(^uint(0) >> 1)
	if offset > maxInt {
		return nil, 0, ErrInvalidLedgerQuery
	}

	// 构建查询条件
	query := d.db.MemberWalletLedger.Query()

	if in.WalletID > 0 {
		query.Where(memberwalletledger.WalletIDEQ(in.WalletID))
	}
	if in.BalanceType > 0 {
		query.Where(memberwalletledger.BalanceTypeEQ(in.BalanceType))
	}
	if in.BusinessType > 0 {
		query.Where(memberwalletledger.BusinessTypeEQ(in.BusinessType))
	}
	if in.BusinessAction > 0 {
		query.Where(memberwalletledger.BusinessActionEQ(in.BusinessAction))
	}
	if in.BusinessNo != "" {
		query.Where(memberwalletledger.BusinessNoEQ(in.BusinessNo))
	}
	if in.OperationID != uuid.Nil {
		query.Where(memberwalletledger.OperationIDEQ(in.OperationID))
	}
	if in.CreatedFrom != nil {
		query.Where(memberwalletledger.CreatedAtGTE(*in.CreatedFrom))
	}
	if in.CreatedBefore != nil {
		query.Where(memberwalletledger.CreatedAtLT(*in.CreatedBefore))
	}

	// Count与列表查询使用相同筛选条件
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count member wallet ledgers: %w", err)
	}
	if total == 0 {
		return []*ent.MemberWalletLedger{}, 0, nil
	}

	// 确定排序方向
	direction := sql.OrderDesc()
	if in.SortOrder == ledgerSortOrderAsc {
		direction = sql.OrderAsc()
	}

	// 增加稳定的次级排序条件
	var orders []memberwalletledger.OrderOption

	switch in.SortBy {
	case ledgerSortByCreatedAt:
		orders = append(orders,
			memberwalletledger.ByCreatedAt(direction),
			memberwalletledger.ByID(sql.OrderDesc()),
		)

	case ledgerSortByChangeAmount:
		orders = append(orders,
			memberwalletledger.ByChangeAmount(direction),
			memberwalletledger.ByCreatedAt(sql.OrderDesc()),
			memberwalletledger.ByID(sql.OrderDesc()),
		)
	}

	items, err := query.Order(orders...).Limit(int(in.PageSize)).Offset(int(offset)).All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list member wallet ledgers: %w", err)
	}

	return items, int64(total), nil
}

// newMemberWalletLedgerCreate 统一构造资金流水创建器
func newMemberWalletLedgerCreate(tx *ent.Tx, in CreateLedgerParams) *ent.MemberWalletLedgerCreate {
	return tx.MemberWalletLedger.Create().
		SetGlobalID(in.GlobalID).             // 流水全局唯一标识
		SetWalletID(in.WalletID).             // 所属钱包ID
		SetMemberID(in.MemberID).             // CRM会员ID
		SetBalanceType(in.BalanceType).       // 余额类型, 具体枚举见 enum.BalanceType
		SetChangeAmount(in.ChangeAmount).     // 变动金额
		SetBalanceBefore(in.BalanceBefore).   // 变动前余额
		SetBalanceAfter(in.BalanceAfter).     // 变动后余额
		SetOperationID(in.OperationID).       // 钱包操作唯一标识
		SetBusinessType(in.BusinessType).     // 一级业务类型, 具体枚举见 enum.BusinessType
		SetBusinessAction(in.BusinessAction). // 具体操作类型, 具体枚举见 enum.BusinessAction
		SetBusinessNo(in.BusinessNo).         // 原始业务单号
		SetCreatedAt(in.CreatedAt)            // 原始资金事件生成时间
}

// CreateManyTx 在当前事务中批量创建资金流水
func (d *MemberWalletLedger) CreateManyTx(ctx context.Context, tx *ent.Tx, items []CreateLedgerParams) error {
	if len(items) == 0 {
		return nil
	}

	// 确保同一批流水属于同一次钱包操作
	first := items[0]
	builders := make([]*ent.MemberWalletLedgerCreate, 0, len(items))

	for _, item := range items {
		// 必须保留原始资金事件中的流水标识和时间
		if item.GlobalID == uuid.Nil || item.CreatedAt.IsZero() {
			return errors.New("member wallet ledger contains invalid event fields")
		}

		// 确保同一批流水属于同一次钱包操作
		if item.WalletID != first.WalletID ||
			item.MemberID != first.MemberID ||
			item.OperationID != first.OperationID ||
			item.BusinessType != first.BusinessType ||
			item.BusinessAction != first.BusinessAction ||
			item.BusinessNo != first.BusinessNo ||
			!item.CreatedAt.Equal(first.CreatedAt) {
			return errors.New("member wallet ledger batch contains inconsistent operation fields")
		}

		builders = append(builders, newMemberWalletLedgerCreate(tx, item))
	}

	return tx.MemberWalletLedger.CreateBulk(builders...).Exec(ctx)
}
