// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package vip

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/vipicongrouppb"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
)

// UpdateIconGroupLogic VIP图标修改逻辑
type UpdateIconGroupLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUpdateIconGroupLogic 绑定保存请求的上下文和日志，此时不调用RPC或写库。
func NewUpdateIconGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateIconGroupLogic {
	return &UpdateIconGroupLogic{
		Logger: logx.WithContext(ctx), // 日志关联当前保存请求。
		ctx:    ctx,                   // 透传登录身份和请求期限。
		svcCtx: svcCtx,                // 复用CRM VIP客户端。
	}
}

// UpdateIconGroup 先由OSS校验图片引用，再调用CRM保存本站指定等级组，不重复上传图片。
func (l *UpdateIconGroupLogic) UpdateIconGroup(req *types.UpdateVipIconGroupRequest) (resp *types.EmptyResponse, err error) {
	// 组编号0至9均有效，必须明确提交；清空需使用原恢复接口，不在修改接口接受空图片。
	if req == nil || req.GroupNo == nil || *req.GroupNo < 0 || *req.GroupNo > 9 || strings.TrimSpace(req.IconUrl) == "" {
		return nil, xerr.BadRequest("common.validation_error")
	}
	// 向本站OSS核对VIP素材和Token所属站点，兼容本站旧图及总站公共默认图。
	if err := resourceupload.Verify(l.ctx, l.svcCtx.Config.OssApiBaseURL,
		"vipicon", strings.TrimSpace(req.IconUrl), l.Logger); err != nil {
		return nil, err
	}
	// 调用CRM保存等级组与图片引用；不再要求对象目录包含等级范围。
	_, err = l.svcCtx.MemberVipRpc.UpdateIconGroup(l.ctx, &vipicongrouppb.UpdateVipIconGroupRequest{
		GroupNo: *req.GroupNo, // 目标等级组编号，0为第一组，不是数据库主键。
		IconUrl: req.IconUrl,  // OSS已检查的Key或永久URL，CRM转换保存值并写库。
	})
	if err != nil {
		return nil, iconRequestError(err)
	}

	return &types.EmptyResponse{}, nil
}
