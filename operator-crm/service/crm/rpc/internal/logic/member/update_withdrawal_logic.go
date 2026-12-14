package memberlogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"

	"oa.98ent.com/p9/common/xerr"
	memberdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateWithdrawalLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateWithdrawalLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateWithdrawalLogic {
	return &UpdateWithdrawalLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateWithdrawalLogic) UpdateWithdrawal(in *memberpb.UpdateMemberSwitchRequest) (_ *memberpb.MemberOperationResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.withdrawal.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	if in.Disabled == nil {
		return nil, xerr.RpcErr(xerr.BadRequest("common.invalidParam"))
	}
	snapshots, err = l.svcCtx.Member.SetWithdrawalDisabledWithAudit(l.ctx, in.GetMemberId(), in.GetDisabled())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	return &memberpb.MemberOperationResponse{}, nil
}
