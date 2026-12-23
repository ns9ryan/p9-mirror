package menu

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

type UpdateMenuLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateMenuLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMenuLogic {
	return &UpdateMenuLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateMenuLogic) UpdateMenu(in *core.UpdateMenuReq) (_ *core.Empty, err error) {
	var before, after model.Menu
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "menu.update", &err, func(businessErr error) audit.Operation {
		operation := audit.Resource(audit.TargetMenu, in.GetId())
		if businessErr == nil {
			operation.Before, operation.After = menuSnapshot(before), menuSnapshot(after)
		}
		return operation
	})()
	before, after, err = l.svcCtx.Deps.UpdateMenuWithSnapshots(l.ctx, service.UpdateMenuReq{
		ID: in.Id, ParentID: in.ParentId, MenuType: logic.ToInt16Ptr(in.MenuType), Path: in.Path, Name: in.Name,
		Component: in.Component, Redirect: in.Redirect, Title: in.Title, Icon: in.Icon, Permission: in.Permission,
		HideMenu: logic.ToInt16Ptr(in.HideMenu), Sort: logic.ToIntPtr(in.Sort), Disabled: logic.ToInt16Ptr(in.Disabled),
	})
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}

func menuSnapshot(menu model.Menu) map[string]any {
	return map[string]any{
		"title": menu.Title, "name": menu.Name, "parentId": menu.ParentID,
		"menuType": menu.MenuType, "path": menu.Path, "component": menu.Component,
		"redirect": menu.Redirect, "icon": menu.Icon, "permission": menu.Permission,
		"hideMenu": menu.HideMenu, "sort": menu.Sort, "disabled": menu.Disabled,
	}
}
