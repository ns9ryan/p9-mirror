package memberlogic

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckMemberAccountLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCheckMemberAccountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckMemberAccountLogic {
	return &CheckMemberAccountLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 检查会员登录账号是否已存在
func (l *CheckMemberAccountLogic) CheckMemberAccount(in *memberpb.CheckMemberAccountReq) (*memberpb.CheckMemberAccountResp, error) {
	// 校验分站运营身份和当前厅
	if _, ok := ctxdata.OperatorOrAgentClaimsFromCtx(l.ctx); !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	// 与创建会员保持一致，查询前去除账号首尾空白
	account := strings.TrimSpace(in.GetAccount())
	if account == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	exists, err := l.svcCtx.Member.UsernameExists(l.ctx, account)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberpb.CheckMemberAccountResp{Exists: exists}, nil
}
