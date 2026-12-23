package memberlogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	memberdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
)

type ResetLoginPasswordLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewResetLoginPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ResetLoginPasswordLogic {
	return &ResetLoginPasswordLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ResetLoginPassword 重置会员登录密码并记录操作审计。
func (l *ResetLoginPasswordLogic) ResetLoginPassword(in *memberpb.ResetMemberLoginPasswordRequest) (_ *memberpb.ResetMemberLoginPasswordResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.password.reset", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	password, snapshots, err := l.svcCtx.Member.ResetLoginPasswordWithAudit(l.ctx, in.GetMemberId())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberpb.ResetMemberLoginPasswordResponse{Password: password}, nil
}
