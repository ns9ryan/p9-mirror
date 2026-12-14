package site

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

type SaveSiteSettingsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSaveSiteSettingsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveSiteSettingsLogic {
	return &SaveSiteSettingsLogic{
		Logger: logx.WithContext(ctx), // 日志关联当前站点请求。
		ctx:    ctx,                   // 当前请求的身份、取消及超时上下文。
		svcCtx: svcCtx,                // 复用管理员API已有的分站基础RPC客户端。
	}
}

// SaveSiteSettings 调用本站 RPC 完整保存九项设置。
func (l *SaveSiteSettingsLogic) SaveSiteSettings(req *types.SaveSiteSettingsRequest) (*types.SaveSiteSettingsResponse, error) {
	// 校验保存所需的登录用户、站点身份及本站 RPC 配置。
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil || claims.UserID <= 0 || claims.OperatorCode == "" {
		return nil, xerr.Forbidden("login user and operator are required")
	}
	if l.svcCtx.OperatorBaseRpc == nil {
		return nil, xerr.Err(http.StatusServiceUnavailable, "Service Unavailable")
	}
	// 调用本站设置保存 RPC，归属和修改人由后端校验。
	result, err := l.svcCtx.OperatorBaseRpc.SaveSiteSettings(
		l.ctx,
		&operatorpb.SaveSiteSettingsRequest{
			SiteTitle:                req.SiteTitle,                // 网站标题
			SiteLogoUrl:              req.SiteLogoUrl,              // 网站 Logo 地址
			EmailLoginLimit:          req.EmailLoginLimit,          // 邮箱登录阈值，0 不限制
			SmsLoginLimit:            req.SmsLoginLimit,            // 短信登录阈值，0 不限制
			MemberPasswordErrorLimit: req.MemberPasswordErrorLimit, // 会员密码错误上限，0 不限制
			IpMemberRegisterLimit:    req.IpMemberRegisterLimit,    // 同一 IP 注册上限，0 不限制
			AgentMemberLimit:         req.AgentMemberLimit,         // 代理会员上限
			RegisterCaptchaMode:      req.RegisterCaptchaMode,      // 注册验证方式
			LoginCaptchaMode:         req.LoginCaptchaMode,         // 登录验证方式
		},
	)
	if err != nil {
		return nil, siteRequestError(l.Logger, err)
	}
	if result == nil {
		return nil, siteRequestError(l.Logger, xerr.InternalServerError("site settings RPC returned no response"))
	}
	// 返回的是 RPC 已提交成功的设置，不在 API 层再次写库或重复裁剪 Logo 地址。
	// 复用查询接口的设置映射，Logo 使用 RPC 拼好的公开地址，0 和空字符串保持原义。
	return &types.SaveSiteSettingsResponse{
		SiteSettingsInfo: *toSiteSettingsInfo(result),
	}, nil
}
