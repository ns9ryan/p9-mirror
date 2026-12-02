package memberwalletlogic

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-wallet/ent"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/internal/dao"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/internal/enum"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/internal/svc"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/ledgerpb"
)

// ListLedgersLogic 处理会员钱包资金流水列表查询
type ListLedgersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewListLedgersLogic 创建会员钱包资金流水查询逻辑
func NewListLedgersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLedgersLogic {
	return &ListLedgersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ListLedgers 查询会员钱包资金流水列表
func (l *ListLedgersLogic) ListLedgers(in *ledgerpb.ListLedgersRequest) (*ledgerpb.ListLedgersResponse, error) {
	// 校验并解析请求参数
	memberID, params, err := parseListLedgersRequest(in)
	if err != nil {
		return nil, err
	}

	// 校验可信厅身份
	if err := validateOperatorCode(l.ctx); err != nil {
		return nil, err
	}

	// 指定会员时, 先查询当前厅的钱包
	if memberID > 0 {
		memberWallet, err := l.svcCtx.DAO.MemberWallet.GetByMemberID(l.ctx, memberID)
		if err != nil {
			if ent.IsNotFound(err) {
				return emptyLedgerResponse(), nil
			}
			return nil, mapListLedgersError(err, l.Logger)
		}

		params.WalletID = memberWallet.ID
	}

	// 查询资金流水
	items, total, err := l.svcCtx.DAO.MemberWalletLedger.List(l.ctx, params)
	if err != nil {
		return nil, mapListLedgersError(err, l.Logger)
	}

	// 转换查询结果
	resp := &ledgerpb.ListLedgersResponse{
		Total:   total,
		Ledgers: make([]*ledgerpb.MemberWalletLedgerItem, 0, len(items)),
	}

	for _, item := range items {
		resp.Ledgers = append(resp.Ledgers, toLedgerItem(item))
	}

	return resp, nil
}

// parseListLedgersRequest 校验并解析资金流水查询请求
func parseListLedgersRequest(in *ledgerpb.ListLedgersRequest) (int64, dao.ListLedgersParams, error) {
	if in == nil {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "资金流水查询请求不能为空")
	}

	memberID := in.GetMemberId()
	if memberID < 0 {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "会员ID无效")
	}

	// 校验余额类型
	balanceType := enum.BalanceType(in.GetBalanceType())
	if balanceType != 0 && !balanceType.IsValid() {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "余额类型无效")
	}

	// 校验业务类型
	businessType := enum.BusinessType(in.GetBusinessType())
	if businessType != 0 && !businessType.IsValid() {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "业务类型无效")
	}

	// 校验具体操作类型必须属于指定业务类型
	businessAction := enum.BusinessAction(in.GetBusinessAction())
	if businessAction != 0 && !businessAction.IsValidFor(businessType) {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "业务操作类型无效")
	}

	if in.GetBusinessNo() != "" && businessType == 0 {
		return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "查询业务单号必须指定业务类型")
	}

	// 解析钱包操作标识
	var operationID uuid.UUID
	if in.GetOperationId() != "" {
		parsed, err := uuid.Parse(in.GetOperationId())
		if err != nil || parsed == uuid.Nil {
			return 0, dao.ListLedgersParams{}, status.Error(codes.InvalidArgument, "钱包操作标识无效")
		}
		operationID = parsed
	}

	// 转换可选时间范围
	var createdFrom, createdBefore *time.Time

	if in.StartAt != nil {
		value := time.UnixMilli(in.GetStartAt())
		createdFrom = &value
	}

	if in.EndAt != nil {
		value := time.UnixMilli(in.GetEndAt())
		createdBefore = &value
	}

	return memberID, dao.ListLedgersParams{
		BalanceType:    int64(balanceType),    // 余额类型, 0表示不限制
		BusinessType:   int64(businessType),   // 一级业务类型, 0表示不限制
		BusinessAction: int64(businessAction), // 具体操作类型, 0表示不限制
		BusinessNo:     in.GetBusinessNo(),    // 原始业务单号
		OperationID:    operationID,           // 钱包操作唯一标识, uuid.Nil表示不限制

		CreatedFrom:   createdFrom,   // 开始时间, 包含
		CreatedBefore: createdBefore, // 结束时间, 不包含

		Page:      in.GetPage(),      // 当前页码, 从1开始
		PageSize:  in.GetPageSize(),  // 每页数量, 最大100
		SortBy:    in.GetSortBy(),    // 排序字段
		SortOrder: in.GetSortOrder(), // 排序方向
	}, nil
}

// toLedgerItem 将 Ent 资金流水转换为 RPC 响应
func toLedgerItem(item *ent.MemberWalletLedger) *ledgerpb.MemberWalletLedgerItem {
	return &ledgerpb.MemberWalletLedgerItem{
		GlobalId:       item.GlobalID.String(),     // 流水全局唯一标识
		OperatorCode:   item.OperatorCode,          // 所属厅业务编码
		WalletId:       item.WalletID,              // 所属钱包ID
		MemberId:       item.MemberID,              // CRM会员ID
		BalanceType:    item.BalanceType,           // 余额类型
		ChangeAmount:   item.ChangeAmount,          // 变动金额
		BalanceBefore:  item.BalanceBefore,         // 变动前余额
		BalanceAfter:   item.BalanceAfter,          // 变动后余额
		OperationId:    item.OperationID.String(),  // 钱包操作唯一标识
		BusinessType:   item.BusinessType,          // 一级业务类型
		BusinessAction: item.BusinessAction,        // 具体操作类型
		BusinessNo:     item.BusinessNo,            // 原始业务单号
		CreatedAt:      item.CreatedAt.UnixMilli(), // 流水创建时间
	}
}

// emptyLedgerResponse 返回空的资金流水列表
func emptyLedgerResponse() *ledgerpb.ListLedgersResponse {
	return &ledgerpb.ListLedgersResponse{
		Ledgers: []*ledgerpb.MemberWalletLedgerItem{},
	}
}

// mapListLedgersError 统一处理资金流水查询错误
func mapListLedgersError(err error, logger logx.Logger) error {
	if err == nil {
		return nil
	}

	// 保留已经转换过的 RPC 错误
	if _, ok := status.FromError(err); ok {
		return err
	}

	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "查询会员钱包资金流水请求已取消")

	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "查询会员钱包资金流水超时")

	case errors.Is(err, dao.ErrInvalidLedgerQuery):
		return status.Error(codes.InvalidArgument, "资金流水查询参数无效")

	default:
		logger.Errorf("list member wallet ledgers failed: %v", err)
		return status.Error(codes.Internal, "查询会员钱包资金流水失败")
	}
}
