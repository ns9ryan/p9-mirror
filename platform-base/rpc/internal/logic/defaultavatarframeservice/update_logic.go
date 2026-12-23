package defaultavatarframeservicelogic

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/platform-base/pkg/i18nkey"
	"oa.98ent.com/p9/platform-base/pkg/resourceurl"
	"oa.98ent.com/p9/platform-base/pkg/rpc/grpcerror"
	"oa.98ent.com/p9/platform-base/rpc/internal/enterror"
	"oa.98ent.com/p9/platform-base/rpc/internal/svc"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/defaultavatarframepb"
)

type UpdateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewUpdateLogic 绑定本次头像框保存上下文和日志，不在构造时查询或修改数据库。
func NewUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateLogic {
	return &UpdateLogic{
		ctx:    ctx,                   // 携带登录身份及调用期限。
		svcCtx: svcCtx,                // 复用数据库及原素材缓存。
		Logger: logx.WithContext(ctx), // 日志关联本次保存请求。
	}
}

// Update 只按已有主键替换图片，记录修改人，不新增记录或删除旧 OSS 文件。
func (l *UpdateLogic) Update(in *defaultavatarframepb.UpdateDefaultAvatarFrameRequest) (_ *defaultavatarframepb.UpdateDefaultAvatarFrameResponse, auditErr error) {
	var savedImage string // 仅成功执行原UPDATE后填入，审计不另查旧图片。
	if l.svcCtx != nil {
		// 沿用CRM图标修改的审计入口，保留原有身份及参数前置校验。
		actionKey := "default-avatar-frame.update" // 与Log Center目录中的动作键一致。
		defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, actionKey, &auditErr, func(businessErr error) audit.Operation {
			operation := audit.Resource("default_avatar_frame", in.GetId())
			if businessErr == nil {
				operation.After = map[string]any{
					"imageUrl": savedImage, // 已保存的对象Key或兼容公开URL，不是原表单内容。
				}
			}
			return operation
		})()
	}
	// 从认证上下文校验总站后台身份，分站用户和预览令牌不能修改总站素材。
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil || claims.UserID <= 0 || !claims.IsPlatform || claims.TokenType == ctxdata.TokenTypePreview {
		return nil, status.Error(codes.PermissionDenied, i18nkey.Forbidden)
	}
	// 修改必须指定已有记录的正整数主键。
	if in == nil || in.Id <= 0 {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}
	// API已向OSS核对素材归属；RPC只保留非空和公开地址转换校验，不重复目录规则。
	value := strings.TrimSpace(in.ImageUrl)
	if value == "" {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}
	// 复用公开素材转换：已知 OSS 前缀裁成 Key，查询时再拼接；旧外链按原地址兼容。
	stored, _, err := resourceurl.Value(value, l.svcCtx.Config.ResourceBaseURL)
	if err != nil {
		return nil, err
	}
	// UpdateOneID 在记录不存在时返回错误，不能通过修改接口创建第 7 张图片。
	err = l.svcCtx.DB.DefaultAvatarFrame.
		UpdateOneID(in.Id).          // 仅定位已有头像框，主键不存在时返回 NotFound。
		SetImageURL(stored).         // 保存转换后的 Key 或兼容的旧公开 URL。
		SetUpdatedBy(claims.UserID). // 修改人取自认证上下文，修改时间沿用 Schema 自动更新。
		Exec(l.ctx)                  // 执行单条更新，保留旧 OSS 图片。
	if err != nil {
		// 复用 Ent 错误转换，记录不存在时保留 NotFound 语义。
		return nil, enterror.Handle(l.Logger, err)
	}
	savedImage = stored // 头像框更新成功后才提供后快照，失败不记录请求值。
	l.svcCtx.BaseData.DefaultAvatarFrame.Invalidate(l.ctx)

	// 修改成功只返回空业务对象，不新增素材或删除旧 OSS 图片。
	return &defaultavatarframepb.UpdateDefaultAvatarFrameResponse{}, nil
}
