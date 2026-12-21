package query

import (
	"encoding/json"
)

var siteDescriptionResource = descriptionResource{
	label: "站点",
	fieldLabels: map[string]string{
		"siteTitle": "网站标题", "siteLogoUrl": "网站 Logo",
		"emailLoginLimit": "邮箱登录阈值", "smsLoginLimit": "短信登录阈值",
		"memberAuthErrorLimit": "会员密码错误次数上限", "ipMemberRegisterLimit": "同 IP 注册会员数上限",
		"agentMemberLimit": "代理会员数上限", "registerCaptchaMode": "注册验证方式", "loginCaptchaMode": "登录验证方式",
	},
	numberLabels: map[string]map[json.Number]string{
		"registerCaptchaMode": {"0": "不验证", "1": "拖拽验证", "2": "图形验证"},
		"loginCaptchaMode":    {"0": "不验证", "1": "拖拽验证", "2": "图形验证"},
	},
}

func describeSiteSelection(event Event, actor string) string {
	if event.Source != "operator-base" || event.Target.Type != "site" {
		return ""
	}
	var label string
	switch event.ActionKey {
	case "site.regions.update":
		label = "经营地区"
	case "site.languages.update":
		label = "开放语言"
	default:
		return ""
	}
	var before, after struct {
		Codes []string
		Names map[string]string
	}
	if json.Unmarshal(event.BeforeSnapshot, &before) != nil || json.Unmarshal(event.AfterSnapshot, &after) != nil {
		return ""
	}
	items := func(codes []string) map[string]string {
		values := make(map[string]string, len(codes))
		for _, code := range codes {
			values[code] = after.Names[code]
		}
		return values
	}
	return describeCollection(actor, describeTarget(*event.Target), label, items(before.Codes), items(after.Codes), "开启了", "关闭了")
}
