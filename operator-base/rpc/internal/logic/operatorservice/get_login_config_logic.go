package operatorservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetLoginConfigLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetLoginConfigLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetLoginConfigLogic {
	return &GetLoginConfigLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取登录配置
func (l *GetLoginConfigLogic) GetLoginConfig(in *operatorpb.GetLoginConfigRequest) (*operatorpb.GetLoginConfigResponse, error) {
	settings, err := getSiteSetting(l.ctx, l.svcCtx, l.Logger)
	if err != nil {
		return nil, siteSettingsError(l.ctx, l.Logger, err)
	}
	if settings == nil {
		// 返回默认配置（所有限制为 0，表示不限制）
		return &operatorpb.GetLoginConfigResponse{
			EmailLoginLimit:          0,
			SmsLoginLimit:            0,
			MemberPasswordErrorLimit: 0,
			LoginCaptchaMode:         0,
		}, nil
	}
	// 返回登录配置
	return &operatorpb.GetLoginConfigResponse{
		EmailLoginLimit:          settings.EmailLoginLimit,
		SmsLoginLimit:            settings.SmsLoginLimit,
		MemberPasswordErrorLimit: settings.MemberPasswordErrorLimit,
		LoginCaptchaMode:         settings.LoginCaptchaMode,
	}, nil
}
