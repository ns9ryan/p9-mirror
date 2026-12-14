package site

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

type GetSiteCodeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetSiteCodeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetSiteCodeLogic {
	return &GetSiteCodeLogic{
		Logger: logx.WithContext(ctx), // 日志关联当前站点请求。
		ctx:    ctx,                   // 当前请求的身份、取消及超时上下文。
		svcCtx: svcCtx,                // 复用管理员API已有的分站基础RPC客户端。
	}
}

// GetSiteCode 只识别站点编码，不查询配置，也不校验登录身份或接口权限。
func (l *GetSiteCodeLogic) GetSiteCode(req *types.GetSiteCodeRequest) (*types.GetSiteCodeResponse, error) {
	if req == nil || req.DomainName == "" {
		return nil, xerr.BadRequest("domain_name is required")
	}
	if l.svcCtx.OperatorBaseRpc == nil {
		return nil, xerr.Err(http.StatusServiceUnavailable, "Service Unavailable")
	}
	// 调用本站 Operator RPC 的 GetSiteCode 方法。
	result, err := l.svcCtx.OperatorBaseRpc.GetSiteCode(
		l.ctx,
		&operatorpb.GetSiteCodeRequest{
			DomainName: req.DomainName, // 后台域名
		},
	)
	if err != nil {
		return nil, siteRequestError(l.Logger, err)
	}
	// 下游返回空响应或空编码都不能当作查询成功，避免前端使用无效站点身份。
	if result.GetOperatorCode() == "" {
		return nil, siteRequestError(l.Logger, xerr.InternalServerError("site code RPC returned no code"))
	}
	return &types.GetSiteCodeResponse{
		OperatorCode: result.GetOperatorCode(), // 只返回域名关联的业务分站编码。
	}, nil
}
