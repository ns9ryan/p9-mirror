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

type ResetAuthErrorsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewResetAuthErrorsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ResetAuthErrorsLogic {
	return &ResetAuthErrorsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ResetAuthErrorsLogic) ResetAuthErrors(in *memberpb.ResetMemberAuthErrorsRequest) (_ *memberpb.MemberOperationResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.auth.errors.reset", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	snapshots, err = l.svcCtx.Member.ResetAuthErrorsWithAudit(l.ctx, in.GetMemberId(), in.GetField())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	return &memberpb.MemberOperationResponse{}, nil
}
