package viplogic

import (
	"context"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/vipicongrouppb"
	"oa.98ent.com/p9/platform-base/pkg/resourceurl"
)

// UpdateIconGroupLogic VIP图标修改逻辑
type UpdateIconGroupLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewUpdateIconGroupLogic 创建VIP图标修改逻辑
func NewUpdateIconGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateIconGroupLogic {
	return &UpdateIconGroupLogic{
		ctx:    ctx,                   // 本次RPC请求的身份及超时上下文。
		svcCtx: svcCtx,                // 复用本站图标DAO和公开前缀配置。
		Logger: logx.WithContext(ctx), // 日志关联本次保存请求。
	}
}

// UpdateIconGroup 保存本站当前图标Key或兼容URL，不上传、复制或删除OSS对象。
func (l *UpdateIconGroupLogic) UpdateIconGroup(in *vipicongrouppb.UpdateVipIconGroupRequest) (_ *vipicongrouppb.UpdateVipIconGroupResponse, auditErr error) {
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.vip.icon.update", &auditErr, func(error) audit.Operation {
		return audit.Operation{TargetType: audit.TargetMemberVIPIconGroup, TargetID: strconv.FormatInt(int64(in.GetGroupNo()), 10)}
	})()
	// 保留登录分站身份校验，本站数据范围仍由认证上下文和Ent拦截器限定。
	_, err := iconOperator(l.ctx)
	if err != nil {
		return nil, err
	}
	// 0组合法；图片不能为空，Key和完整URL继续使用原icon_url请求字段。
	iconURL := strings.TrimSpace(in.GetIconUrl())
	if in == nil || in.GetGroupNo() < 0 || in.GetGroupNo() > 9 || iconURL == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}
	// API已通过OSS校验素材；此处仅转换保存值，等级范围不再与图片目录耦合。
	stored, _, err := resourceurl.Value(iconURL, l.svcCtx.Config.ResourceBaseURL)
	if err != nil {
		return nil, err
	}

	// 复用保存DAO，在同一事务内补齐本站十组空记录并保存目标图片；失败时复用数据库错误分类。
	if err := l.svcCtx.DAO.MemberVipIconGroup.Update(l.ctx, in.GetGroupNo(), stored); err != nil {
		return nil, iconDBError(err)
	}

	// DAO事务成功提交后仅返回空业务对象，图片展示地址由原查询接口提供。
	return &vipicongrouppb.UpdateVipIconGroupResponse{}, nil
}
