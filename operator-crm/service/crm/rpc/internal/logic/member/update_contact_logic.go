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

type UpdateContactLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateContactLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateContactLogic {
	return &UpdateContactLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateContactLogic) UpdateContact(in *memberpb.UpdateMemberContactRequest) (_ *memberpb.MemberOperationResponse, err error) {
	var snapshots memberdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.contact.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetMember, err)
	})()
	if in.AvatarId != nil || in.AvatarFrameId != nil {
		images, err := NewListImagesLogic(l.ctx, l.svcCtx).ListImages(&memberpb.ListMemberImagesRequest{})
		if err != nil {
			return nil, err
		}
		valid := func(id int64, list []*memberpb.MemberImageResource) bool {
			for _, v := range list {
				if id > 0 && v.Id == id {
					return true
				}
			}
			return false
		}
		if (in.AvatarId != nil && !valid(*in.AvatarId, images.Avatars)) || (in.AvatarFrameId != nil && !valid(*in.AvatarFrameId, images.AvatarFrames)) {
			return nil, xerr.RpcErr(xerr.BadRequest("common.invalidParam"))
		}
	}

	result, err := l.svcCtx.Member.UpdateContactWithResult(l.ctx, in, l.svcCtx.Cryptor)
	snapshots = result.Audit
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	l.svcCtx.KafkaEventHandler.PublishMemberProfileUpdatedEvent(l.ctx, result.BeforeProfile, result.AfterProfile)
	if result.BeforeAuth != nil {
		l.svcCtx.KafkaEventHandler.PublishMemberAuthUpdatedEvent(
			l.ctx,
			in.MemberId,
			result.AfterProfile.OperatorCode,
			result.AfterProfile.UpdatedAt,
			result.BeforeAuth,
			result.AfterAuth,
		)
	}

	return &memberpb.MemberOperationResponse{}, nil
}
