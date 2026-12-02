package resource

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
)

// UploadResourceLogic 分站上传VIP、本站Logo或通用图片，不保存业务配置。
type UploadResourceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUploadResourceLogic 绑定认证上下文、请求日志及现有分站客户端。
func NewUploadResourceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UploadResourceLogic {
	return &UploadResourceLogic{
		Logger: logx.WithContext(ctx), // 日志关联当前上传请求。
		ctx:    ctx,                   // 透传登录身份、令牌及请求期限。
		svcCtx: svcCtx,                // 复用本站配置中的OSS地址。
	}
}

// UploadResource 只取 Token 中的站点，拒绝总站、代理、预览身份和任意路径参数。
func (l *UploadResourceLogic) UploadResource(form *resourceupload.Form) (*types.UploadResourceResponse, error) {
	// 本接口只允许本站运营后台；OSS继续按同一Token核对分站编码和图片路径。
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.Forbidden("common.forbidden")
	}
	if claims.IsPlatform || claims.TokenType == ctxdata.TokenTypePreview ||
		strings.TrimSpace(claims.OperatorCode) == "" || ctxdata.RawTokenFromCtx(l.ctx) == "" {
		return nil, xerr.Forbidden("common.forbidden")
	}
	if form == nil {
		return nil, xerr.BadRequest("common.validation_error")
	}
	// 共用HTTP转发，目标OSS按YAML统一校验图片，且必须连接同一分站Core认证令牌。
	result, err := resourceupload.Upload(l.ctx, l.svcCtx.Config.OssApiBaseURL, form, l.Logger)
	if err != nil {
		return nil, err
	}
	return &types.UploadResourceResponse{
		Url:          result.Url,          // 已核对本站归属的永久地址。
		Key:          result.Key,          // OSS按Token规划的本站对象Key，不在调用端拼目录。
		Scene:        result.Scene,        // 本次选定的场景。
		Visibility:   result.Visibility,   // 固定公开。
		UrlExpiresIn: result.UrlExpiresIn, // 永久地址为 0。
	}, nil
}
