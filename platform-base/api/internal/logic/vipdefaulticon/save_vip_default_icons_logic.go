// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package vipdefaulticon

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/xerr"

	"oa.98ent.com/p9/platform-base/api/internal/svc"
	"oa.98ent.com/p9/platform-base/api/internal/types"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/vipdefaulticonpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type SaveVipDefaultIconsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewSaveVipDefaultIconsLogic 绑定图标保存的上下文和日志，此时不写入配置。
func NewSaveVipDefaultIconsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveVipDefaultIconsLogic {
	return &SaveVipDefaultIconsLogic{
		Logger: logx.WithContext(ctx), // 日志关联本次VIP默认图标保存请求。
		ctx:    ctx,                   // 携带总站身份和请求期限。
		svcCtx: svcCtx,                // 复用OSS地址及原默认图标RPC客户端。
	}
}

// SaveVipDefaultIcons 保存本次提交的默认图标组。
func (l *SaveVipDefaultIconsLogic) SaveVipDefaultIcons(req *types.SaveVipDefaultIconsRequest) (*types.SaveVipDefaultIconsResponse, error) {
	// 每次允许提交1至10组，具体等级范围及重复组由原RPC继续校验。
	if req == nil || len(req.List) == 0 || len(req.List) > 10 {
		return nil, xerr.BadRequest("common.validation_error")
	}
	// 只转换本次提交的等级组；未提交的组不补入请求，由 RPC 保持原值。
	list := make([]*vipdefaulticonpb.VipDefaultIconGroupInfo, 0, len(req.List))
	for _, item := range req.List {
		// 清空不访问OSS；非空图片由OSS统一识别新旧目录和总站归属，不再绑定等级目录。
		if value := strings.TrimSpace(item.IconUrl); value != "" {
			if err := resourceupload.Verify(l.ctx, l.svcCtx.Config.OssApiBaseURL,
				"vipicon", value, l.Logger); err != nil {
				return nil, err
			}
		}
		list = append(list, &vipdefaulticonpb.VipDefaultIconGroupInfo{
			MinLevel: item.MinLevel, // 本次保存组的等级下限，0 级有效。
			MaxLevel: item.MaxLevel, // 等级上限，由 RPC 核对是否等于下限加 9。
			IconUrl:  item.IconUrl,  // 已经OSS检查的图片引用；空串清空，不与等级目录绑定。
		})
	}
	// 直接调用默认图标保存 RPC，地址转 Key；修改人随认证上下文透传，客户端不能自行指定。
	_, err := l.svcCtx.VipDefaultIconRpc.Save(l.ctx, &vipdefaulticonpb.SaveVipDefaultIconsRequest{
		List: list, // 只提交本次修改的组，未提交组保持原值。
	})
	if err != nil {
		return nil, err
	}
	// RPC 事务提交成功后返回空业务对象，失败时保留原错误。
	return &types.SaveVipDefaultIconsResponse{}, nil
}
