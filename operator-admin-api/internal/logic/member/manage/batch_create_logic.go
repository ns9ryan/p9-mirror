package manage

import (
	"context"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/managepb"
)

type BatchCreateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewBatchCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchCreateLogic {
	return &BatchCreateLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *BatchCreateLogic) BatchCreate(req *types.BatchCreateMembersRequest) (*types.BatchCreateMembersResponse, error) {
	// 获取当前厅的结算币种
	siteResp, err := l.svcCtx.OperatorBaseRpc.GetSiteConfig(l.ctx, &operatorpb.GetSiteConfigRequest{})
	if err != nil {
		return nil, err
	}

	currencyCode := strings.TrimSpace(siteResp.GetSiteConfig().GetSettlementCurrencyCode())
	if currencyCode == "" {
		return nil, status.Error(codes.FailedPrecondition, "当前厅未配置结算币种")
	}
	// 转发批量创建请求，并为大批量处理单独设置 RPC 客户端超时。
	resp, err := l.svcCtx.MemberRpc.BatchCreate(l.ctx, &memberpb.BatchCreateMembersRequest{
		AccountPrefix: req.AccountPrefix,
		AccountSuffix: req.AccountSuffix,
		Count:         req.Count,
		AgentId:       req.AgentId,
	}, zrpc.WithCallTimeout(10*time.Minute))
	if err != nil {
		return nil, err
	}
	// 将 CRM 返回的会员标识转换为前端响应结构。
	members := make([]types.BatchCreatedMember, 0, len(resp.GetMembers()))
	for _, member := range resp.GetMembers() {
		members = append(members, types.BatchCreatedMember{
			Id: member.GetId(), Code: member.GetCode(), Account: member.GetAccount(),
		})
		_, err = l.svcCtx.MemberWalletRpc.CreateWallet(l.ctx, &managepb.CreateWalletRequest{
			MemberId:       member.GetId(),             // CRM会员ID
			MemberGlobalId: member.GetMemberGlobalId(), // CRM会员全局标识
			CurrencyCode:   currencyCode,               // 当前厅结算币种
		})
		if err != nil {
			// CRM已提交, 钱包失败不能视为整个创建流程已回滚
			l.Errorf("create member wallet failed, member_id=%d, member_global_id=%s: %v",
				member.GetId(), member.GetMemberGlobalId(), err)

			return nil, status.Errorf(
				codes.FailedPrecondition,
				"会员已创建（ID=%d），但钱包初始化失败，请勿重复创建",
				member.GetId(),
			)
		}
	}
	return &types.BatchCreateMembersResponse{Members: members}, nil
}
