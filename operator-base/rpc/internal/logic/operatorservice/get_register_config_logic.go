package operatorservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

type GetRegisterConfigLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetRegisterConfigLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRegisterConfigLogic {
	return &GetRegisterConfigLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetRegisterConfig 获取注册配置，包括邮箱/短信登录限制、密码错误限制、IP注册限制、验证码模式、分站状态、时区、H5域名等
func (l *GetRegisterConfigLogic) GetRegisterConfig(in *operatorpb.GetRegisterConfigRequest) (*operatorpb.GetRegisterConfigResponse, error) {
	l.Infof("🟢 步骤1：获取注册配置, operator_code=%s", in.OperatorCode)
	// 使用公开版本的配置查询（不需要登录身份）
	extSettings, err := getSiteSettingExtendedPublic(l.ctx, l.svcCtx, l.Logger, in.OperatorCode)
	if err != nil {
		return nil, err
	}

	resp := &operatorpb.GetRegisterConfigResponse{
		OperatorStatus: 1,  // 默认正常状态
		H5DomainName:   "", // 默认空域名
	}

	// 如果获取到分站信息，使用分站的时区和状态
	if extSettings != nil {
		l.Infof("🟢 步骤1.1：从扩展配置获取操作员状态、H5域名")
		resp.OperatorStatus = extSettings.OperatorStatus
		resp.H5DomainName = extSettings.H5DomainName
		resp.SettlementCurrencyCode = extSettings.SettlementCurrencyCode

		// 如果获取到注册配置设置
		if extSettings.Setting != nil {
			l.Infof("🟢 步骤1.2：从扩展配置获取注册限制")
			resp.IpMemberRegisterLimit = extSettings.Setting.IPMemberRegisterLimit
			resp.RegisterCaptchaMode = extSettings.Setting.RegisterCaptchaMode
			resp.AgentMemberLimit = extSettings.Setting.AgentMemberLimit
		}
	}

	l.Infof("🟢 步骤1：获取注册配置成功, operator_code=%s, 状态=%d, H5域名=%s", in.OperatorCode, resp.OperatorStatus, resp.H5DomainName)
	return resp, nil
}
