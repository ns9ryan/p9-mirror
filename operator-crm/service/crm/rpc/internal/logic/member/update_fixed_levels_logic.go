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

type UpdateFixedLevelsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateFixedLevelsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateFixedLevelsLogic {
	return &UpdateFixedLevelsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateFixedLevelsLogic) UpdateFixedLevels(in *memberpb.UpdateMemberFixedLevelsRequest) (_ *memberpb.UpdateMemberLevelsResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.level.fixed.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	snapshots, err = l.svcCtx.Member.UpdateFixedLevelsWithAudit(l.ctx, in.GetMemberId(), in.GetFixedLevelIds())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	return &memberpb.UpdateMemberLevelsResponse{}, nil
}
