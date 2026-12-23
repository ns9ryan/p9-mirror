package api

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/logic"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/model"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateApiLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateApiLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateApiLogic {
	return &UpdateApiLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateApiLogic) UpdateApi(in *core.UpdateApiReq) (_ *core.Empty, err error) {
	var before, after model.API
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "api.update", &err, func(businessErr error) audit.Operation {
		operation := audit.Resource(audit.TargetAPI, in.GetId())
		if businessErr == nil {
			operation.Before = apiSnapshot(before)
			operation.After = apiSnapshot(after)
		}
		return operation
	})()
	before, after, err = l.svcCtx.Deps.UpdateAPIWithSnapshots(l.ctx, service.UpdateAPIReq{
		ID: in.Id, Description: in.Description, APIGroup: in.ApiGroup, Method: in.Method,
		Path: in.Path, IsRequired: logic.ToInt16Ptr(in.IsRequired), ServiceName: in.ServiceName,
	})
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}

func apiSnapshot(row model.API) map[string]any {
	return map[string]any{
		"endpoint":    row.Method + " " + row.Path,
		"description": row.Description, "apiGroup": row.APIGroup, "method": row.Method,
		"path": row.Path, "isRequired": row.IsRequired, "serviceName": row.ServiceName,
	}
}
