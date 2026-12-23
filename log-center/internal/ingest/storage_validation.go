// 本文件负责审计记录及其快照的存储兼容性校验。
package ingest

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// validStorage 校验事件快照及分类字段能否按现有存储约定保存。
func validStorage(r row) bool {
	if r.Classification != nil {
		raw, err := json.Marshal(r.Classification)
		if err != nil || !validAuditJSON(raw) || r.Classification.ActionKey == "" || r.Classification.ActionName == "" {
			return false
		}
	}
	detail := r.mongoDetail()
	for _, value := range []string{r.SiteCode, rawString(r.ActionKey), rawString(r.MenuCode), rawString(r.ModuleCode)} {
		if len(value) > 128 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return false
		}
	}
	for _, value := range []string{detail.DescriptionKey, rawString(detail.ActionName)} {
		if utf8.RuneCountInString(value) > 255 || strings.ContainsRune(value, 0) {
			return false
		}
	}
	// JSON 原文中的转义不会变成数据库字符串列中的零字节。
	// 已提取为独立字段的值仍拦截 NUL，避免 Doris 字符串索引和筛选的版本兼容问题。
	for _, value := range []string{
		detail.Realm, detail.FailReason, detail.ActorID, detail.ActorAccount, detail.ActorType,
		rawString(detail.ActionKey), rawString(detail.MenuCode), rawString(detail.ModuleCode),
		detail.TargetType, detail.TargetID, detail.Account, detail.SubjectType,
		detail.ClientIP, detail.DeviceType, detail.UDID, detail.SessionID,
	} {
		if strings.ContainsRune(value, 0) {
			return false
		}
	}
	for _, raw := range []json.RawMessage{r.Payload, r.BeforeSnapshot, r.AfterSnapshot, detail.Location} {
		if len(raw) > 0 && !validAuditJSON(raw) {
			return false
		}
	}
	return true
}

// validAuditJSON 校验原文的 UTF-8 和 JSON 语法，允许合法的 Unicode 转义。
func validAuditJSON(raw json.RawMessage) bool {
	return utf8.Valid(raw) && json.Valid(raw)
}
