package resource

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/platform-base/api/internal/svc"
	"oa.98ent.com/p9/platform-base/api/internal/types"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
)

// UploadResourceLogic 总站素材上传，不保存配置或删除旧图片。
type UploadResourceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUploadResourceLogic 绑定当前请求日志和服务端 OSS 配置。
func NewUploadResourceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UploadResourceLogic {
	return &UploadResourceLogic{
		Logger: logx.WithContext(ctx), // 关联本次请求日志。
		ctx:    ctx,                   // 携带认证身份及请求取消信号。
		svcCtx: svcCtx,                // 复用已配置的总站 OSS 地址。
	}
}

// UploadResource 允许总站后台上传默认素材及通用图片，分站、代理和预览身份不能使用。
func (l *UploadResourceLogic) UploadResource(form *resourceupload.Form) (resp *types.UploadResourceResponse, auditErr error) {
	// 上传没有对应的业务RPC，在本入口按实际OSS结果记录一次；不记录图片内容、Token或签名URL。
	actionKey := "resource.upload" // 与Log Center目录中的动作键一致。
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, actionKey, &auditErr, func(businessErr error) audit.Operation {
		operation := audit.Operation{} // 对象Key可能超过目标ID长度限制，放入后快照。
		if businessErr == nil && resp != nil {
			operation.After = map[string]any{
				"key":           resp.Key,        // OSS已确认且经过原归属校验的对象路径。
				"scene":         resp.Scene,      // 实际上传场景。
				"visibility":    resp.Visibility, // 当前入口固定public。
				"affectedCount": 1,               // 本接口一次成功上传一张图片。
			}
		}
		return operation
	})()
	// 先限制本接口为总站后台使用，再将认证上下文的Token交给OSS，不能从表单指定身份。
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil || claims.UserID <= 0 || !claims.IsPlatform || claims.TokenType == ctxdata.TokenTypePreview {
		return nil, xerr.Forbidden("common.forbidden")
	}
	if ctxdata.RawTokenFromCtx(l.ctx) == "" {
		return nil, xerr.Forbidden("common.forbidden")
	}
	if form == nil {
		return nil, xerr.BadRequest("common.validation_error")
	}
	// 共用表单及HTTP转发；OSS按YAML统一检查图片，并再次验证总站Token和上传权限。
	result, err := resourceupload.Upload(l.ctx, l.svcCtx.Config.OssApiBaseURL, form, l.Logger)
	if err != nil {
		return nil, err
	}
	return &types.UploadResourceResponse{
		Url:          result.Url,          // 已核对的永久公开地址。
		Key:          result.Key,          // OSS统一规划的桶内路径，不在此处拼接目录。
		Scene:        result.Scene,        // 与本次请求一致的场景。
		Visibility:   result.Visibility,   // 固定公开。
		UrlExpiresIn: result.UrlExpiresIn, // 永久地址为 0。
	}, nil
}
