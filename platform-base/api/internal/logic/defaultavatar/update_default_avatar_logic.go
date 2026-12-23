package defaultavatar

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/xerr"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/platform-base/api/internal/svc"
	"oa.98ent.com/p9/platform-base/api/internal/types"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/defaultavatarpb"
)

type UpdateDefaultAvatarLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUpdateDefaultAvatarLogic 绑定修改请求的上下文和日志，此时不修改素材。
func NewUpdateDefaultAvatarLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateDefaultAvatarLogic {
	return &UpdateDefaultAvatarLogic{
		Logger: logx.WithContext(ctx), // 日志关联本次头像修改请求。
		ctx:    ctx,                   // 携带登录身份和请求期限。
		svcCtx: svcCtx,                // 复用OSS地址及原头像RPC客户端。
	}
}

// UpdateDefaultAvatar 只修改已有默认头像，修改人由 RPC 从认证上下文获取。
func (l *UpdateDefaultAvatarLogic) UpdateDefaultAvatar(req *types.UpdateDefaultAvatarRequest) (*types.UpdateDefaultAvatarResponse, error) {
	// 只接受已有头像主键和非空图片引用，不通过修改接口新增记录或清空图片。
	if req == nil || req.Id <= 0 || strings.TrimSpace(req.ImageUrl) == "" {
		return nil, xerr.BadRequest("common.validation_error")
	}
	// OSS核对新旧头像路径和总站归属；校验失败时不调用保存RPC。
	if err := resourceupload.Verify(l.ctx, l.svcCtx.Config.OssApiBaseURL,
		"default_avatar", strings.TrimSpace(req.ImageUrl), l.Logger); err != nil {
		return nil, err
	}
	// 调用本站RPC核对已有记录并保存图片引用和修改人，不再重复OSS路径规则。
	_, err := l.svcCtx.DefaultAvatarRpc.Update(l.ctx, &defaultavatarpb.UpdateDefaultAvatarRequest{
		Id:       req.Id,       // 要修改的已有头像主键，不创建新记录。
		ImageUrl: req.ImageUrl, // 已由OSS核对类型及归属的URL或Key，交给RPC转换保存。
	})
	if err != nil {
		return nil, err
	}
	// RPC 修改成功后返回空业务对象，不在 API 另行写库。
	return &types.UpdateDefaultAvatarResponse{}, nil
}
