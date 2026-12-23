package service

import (
	"oa.98ent.com/p9/core/rpc/model"
)

func roleAuditFields(row *model.Role) map[string]any {
	return map[string]any{"roleName": row.RoleName, "description": row.Description, "status": row.Status, "sortNo": row.SortNo}
}

func userAuditFields(row *model.User) map[string]any {
	return map[string]any{"username": row.Username, "displayName": row.DisplayName, "status": row.Status}
}

func whitelistAuditFields(row *model.User) map[string]any {
	return map[string]any{"username": row.Username, "whitelistEnabled": row.IPWhitelistEnabled, "whitelist": append([]string{}, row.IPWhitelist...)}
}

func i18nAuditFields(row model.I18n) map[string]any {
	return map[string]any{"transKey": row.TransKey, "value": row.Value, "i18nGroup": row.I18nGroup, "i18nCode": row.I18nCode, "lang": row.Lang}
}

func languageAuditFields(row model.I18nLang) map[string]any {
	return map[string]any{"name": row.Name, "lang": row.Lang, "i18nKey": row.I18nKey, "disabled": row.Disabled, "sortNo": row.SortNo}
}
