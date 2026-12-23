package timezoneservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-base/pkg/i18nkey"
	"oa.98ent.com/p9/platform-base/pkg/rpc/grpcerror"
	"oa.98ent.com/p9/platform-base/rpc/internal/enterror"
	"oa.98ent.com/p9/platform-base/rpc/internal/svc"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/timezonepb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateLogic {
	return &UpdateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Update 修改时区
func (l *UpdateLogic) Update(in *timezonepb.UpdateTimezoneRequest) (_ *timezonepb.UpdateTimezoneResponse, auditErr error) {
	operation := audit.Resource("timezone", in.GetId())
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "timezone.update", &auditErr, func(error) audit.Operation {
		return operation
	})()

	// 时区ID必须大于0
	if in.GetId() <= 0 {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}

	// 至少需要修改一个字段
	if in.Status == nil {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}

	// 修改时区
	saved, err := l.svcCtx.DB.Timezone.
		UpdateOneID(in.Id).
		SetNillableStatus(in.Status). // 状态: 1启用, 2停用
		Save(l.ctx)
	if err != nil {
		// 转换Ent错误为gRPC错误
		return nil, enterror.Handle(l.Logger, err)
	}

	if l.svcCtx.LogCenterRpc != nil {
		operation.After = map[string]any{"code": saved.Code, "status": saved.Status}
	}

	l.svcCtx.BaseData.Timezone.Invalidate(l.ctx)

	// 返回修改结果
	return &timezonepb.UpdateTimezoneResponse{}, nil
}
