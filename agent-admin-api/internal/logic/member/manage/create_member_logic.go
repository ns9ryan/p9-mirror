// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/managepb"
	"strings"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateMemberLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 创建会员
func NewCreateMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateMemberLogic {
	return &CreateMemberLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateMemberLogic) CreateMember(req *types.CreateMemberReq) (resp *types.CreateMemberResp, err error) {

	// 获取当前厅的结算币种
	siteResp, err := l.svcCtx.OperatorBaseRpc.GetSiteConfig(l.ctx, &operatorpb.GetSiteConfigRequest{})
	if err != nil {
		return nil, err
	}

	currencyCode := strings.TrimSpace(siteResp.GetSiteConfig().GetSettlementCurrencyCode())
	if currencyCode == "" {
		return nil, status.Error(codes.FailedPrecondition, "当前厅未配置结算币种")
	}

	if req == nil {
		req = &types.CreateMemberReq{}
	}
	agentId := ctxdata.UserIDFromCtx(l.ctx)
	pbReq := &memberpb.CreateMemberRequest{
		Account:  req.Account,
		Password: req.Password,
		AgentId:  agentId,
	}
	if req.Nickname != "" {
		pbReq.Nickname = &req.Nickname
	}
	if req.Remark != "" {
		pbReq.Remark = &req.Remark
	}
	memberResp, err := l.svcCtx.MemberRpc.Create(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}

	// CRM创建成功后初始化会员钱包
	_, err = l.svcCtx.MemberWalletRpc.CreateWallet(l.ctx, &managepb.CreateWalletRequest{
		MemberId:       memberResp.GetId(),             // CRM会员ID
		MemberGlobalId: memberResp.GetMemberGlobalId(), // CRM会员全局标识
		CurrencyCode:   currencyCode,                   // 当前厅结算币种
	})
	if err != nil {
		// CRM已提交, 钱包失败不能视为整个创建流程已回滚
		l.Errorf("create member wallet failed, member_id=%d, member_global_id=%s: %v",
			memberResp.GetId(), memberResp.GetMemberGlobalId(), err)

		return nil, status.Errorf(
			codes.FailedPrecondition,
			"会员已创建（ID=%d），但钱包初始化失败，请勿重复创建",
			memberResp.GetId(),
		)
	}

	return &types.CreateMemberResp{
		Id:             memberResp.GetId(),
		Code:           memberResp.GetCode(),
		MemberGlobalId: memberResp.GetMemberGlobalId(),
	}, nil
}
