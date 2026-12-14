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

type UpdateAutoLevelLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateAutoLevelLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAutoLevelLogic {
	return &UpdateAutoLevelLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateAutoLevelLogic) UpdateAutoLevel(in *memberpb.UpdateMemberAutoLevelRequest) (_ *memberpb.UpdateMemberLevelsResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.level.auto.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	snapshots, err = l.svcCtx.Member.UpdateAutoLevelWithAudit(l.ctx, in.GetMemberId(), in.GetAutoLevelId())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	return &memberpb.UpdateMemberLevelsResponse{}, nil
}
