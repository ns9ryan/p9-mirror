// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package wallet_ledger

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/ledgerpb"
)

// ListLogic 会员钱包资金流水列表逻辑
type ListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListLogic 创建会员钱包资金流水列表逻辑
func NewListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLogic {
	return &ListLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// List 查询会员钱包资金流水列表
func (l *ListLogic) List(req *types.ListMemberWalletLedgersRequest) (resp *types.ListMemberWalletLedgersResponse, err error) {
	var (
		memberID       int64
		memberCodeByID = make(map[int64]string)
	)

	// 指定会员编号时, 先通过CRM查询内部会员ID
	if req.MemberCode != "" {
		memberResp, err := l.svcCtx.MemberRpc.GetBasicInfo(l.ctx, &memberpb.GetMemberContextRequest{
			MemberCode: req.MemberCode,
		})
		if err != nil {
			return nil, err
		}

		memberID = memberResp.GetId()
		memberCodeByID[memberID] = memberResp.GetCode()
	}

	// 构建钱包RPC请求
	rpcReq := &ledgerpb.ListLedgersRequest{
		MemberId:       memberID,           // CRM会员ID, 0表示查询全部
		BalanceType:    req.BalanceType,    // 余额类型
		BusinessType:   req.BusinessType,   // 一级业务类型
		BusinessAction: req.BusinessAction, // 具体操作类型
		BusinessNo:     req.BusinessNo,     // 原始业务单号
		OperationId:    req.OperationId,    // 钱包操作唯一标识

		StartAt: req.StartAt, // 开始时间, 包含
		EndAt:   req.EndAt,   // 结束时间, 不包含

		Page:      req.Page,      // 当前页码
		PageSize:  req.PageSize,  // 每页数量
		SortBy:    req.SortBy,    // 排序字段
		SortOrder: req.SortOrder, // 排序方向
	}

	// 查询钱包资金流水
	rpcResp, err := l.svcCtx.MemberWalletRpc.ListLedgers(l.ctx, rpcReq)
	if err != nil {
		return nil, err
	}

	// 转换资金流水列表
	ledgers := rpcResp.GetLedgers()

	// 查询全厅流水时, 批量补充当前页会员编号
	if req.MemberCode == "" && len(ledgers) > 0 {
		memberIDSet := make(map[int64]struct{}, len(ledgers))
		memberIDs := make([]int64, 0, len(ledgers))

		for _, item := range ledgers {
			id := item.GetMemberId()
			if _, exists := memberIDSet[id]; exists {
				continue
			}

			memberIDSet[id] = struct{}{}
			memberIDs = append(memberIDs, id)
		}

		memberResp, err := l.svcCtx.MemberRpc.BatchGetMemberCodes(l.ctx, &memberpb.BatchGetMemberCodesRequest{
			MemberIds: memberIDs,
		})
		if err != nil {
			return nil, err
		}

		// 按会员ID建立编号映射, 不依赖CRM返回顺序
		for _, item := range memberResp.GetMemberCodeItems() {
			memberCodeByID[item.GetMemberId()] = item.GetMemberCode()
		}
	}

	// 转换资金流水列表
	list := make([]types.MemberWalletLedgerItem, 0, len(ledgers))

	for _, item := range ledgers {
		list = append(list, types.MemberWalletLedgerItem{
			GlobalId:       item.GetGlobalId(),                 // 流水全局唯一标识
			OperatorCode:   item.GetOperatorCode(),             // 所属厅业务编码
			WalletId:       item.GetWalletId(),                 // 所属钱包ID
			MemberId:       item.GetMemberId(),                 // CRM会员ID
			MemberCode:     memberCodeByID[item.GetMemberId()], // 会员对外编号
			BalanceType:    item.GetBalanceType(),              // 余额类型
			ChangeAmount:   item.GetChangeAmount(),             // 变动金额
			BalanceBefore:  item.GetBalanceBefore(),            // 变动前余额
			BalanceAfter:   item.GetBalanceAfter(),             // 变动后余额
			OperationId:    item.GetOperationId(),              // 钱包操作唯一标识
			BusinessType:   item.GetBusinessType(),             // 一级业务类型
			BusinessAction: item.GetBusinessAction(),           // 具体操作类型
			BusinessNo:     item.GetBusinessNo(),               // 原始业务单号
			CreatedAt:      item.GetCreatedAt(),                // 流水创建时间
		})
	}

	return &types.ListMemberWalletLedgersResponse{
		Total: rpcResp.GetTotal(),
		List:  list,
	}, nil
}
