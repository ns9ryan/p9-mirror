package operatorservicelogic

import "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"

func siteSettingsSnapshot(settings *operatorpb.SiteSettingsModel) map[string]any {
	return map[string]any{
		"siteTitle":             settings.GetSiteTitle(),
		"siteLogoUrl":           settings.GetSiteLogoUrl(),
		"emailLoginLimit":       settings.GetEmailLoginLimit(),
		"smsLoginLimit":         settings.GetSmsLoginLimit(),
		"memberAuthErrorLimit":  settings.GetMemberPasswordErrorLimit(),
		"ipMemberRegisterLimit": settings.GetIpMemberRegisterLimit(),
		"agentMemberLimit":      settings.GetAgentMemberLimit(),
		"registerCaptchaMode":   settings.GetRegisterCaptchaMode(),
		"loginCaptchaMode":      settings.GetLoginCaptchaMode(),
	}
}
