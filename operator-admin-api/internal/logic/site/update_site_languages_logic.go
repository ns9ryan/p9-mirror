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

type UpdateSiteLanguagesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateSiteLanguagesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateSiteLanguagesLogic {
	return &UpdateSiteLanguagesLogic{
		Logger: logx.WithContext(ctx), // 日志关联当前站点请求。
		ctx:    ctx,                   // 当前请求的身份、取消及超时上下文。
		svcCtx: svcCtx,                // 复用管理员API已有的分站基础RPC客户端。
	}
}

// UpdateSiteLanguages 调用本站 RPC 保存开放语言完整勾选结果。
func (l *UpdateSiteLanguagesLogic) UpdateSiteLanguages(req *types.UpdateSiteLanguagesRequest) (*types.UpdateSiteLanguagesResponse, error) {
	// 复用认证中间件中的站点编码，不接受 Host 或正文指定其他站点。
	if ctxdata.OperatorCodeFromCtx(l.ctx) == "" {
		return nil, xerr.Forbidden("login operator is required")
	}
	if l.svcCtx.OperatorBaseRpc == nil {
		return nil, xerr.Err(http.StatusServiceUnavailable, "Service Unavailable")
	}
	// 调用本站 Operator RPC 的 UpdateSiteLanguages 方法。
	result, err := l.svcCtx.OperatorBaseRpc.UpdateSiteLanguages(
		l.ctx,
		&operatorpb.UpdateSiteLanguagesRequest{
			LanguageCodes: req.LanguageCodes, // 本站勾选的语言编码
		},
	)
	if err != nil {
		return nil, siteRequestError(l.Logger, err)
	}
	if result == nil {
		return nil, siteRequestError(l.Logger, xerr.InternalServerError("update languages RPC returned no response"))
	}
	return &types.UpdateSiteLanguagesResponse{
		LanguageCodes: append([]string{}, result.GetLanguageCodes()...),
	}, nil
}
