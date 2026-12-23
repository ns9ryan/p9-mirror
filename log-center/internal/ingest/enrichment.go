// 本文件负责审计事件的设备和网络归属地信息补充。
package ingest

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"oa.98ent.com/p9/log-center/internal/redaction"
)

type Location struct {
	Country  string `json:"country,omitempty"`
	Province string `json:"province,omitempty"`
	City     string `json:"city,omitempty"`
}

type Classification struct {
	MenuCode       string `json:"menuCode"`
	ModuleCode     string `json:"moduleCode"`
	DescriptionKey string `json:"descriptionKey"`
}

type ipLocation struct {
	Prefix netip.Prefix
	Location
}

type Enrichment struct {
	actions   map[string]Classification
	locations []ipLocation
}

// LoadEnrichment 加载用于审计字段补充的本地配置。
func LoadEnrichment(path string) (*Enrichment, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var config struct {
		Actions   map[string]Classification
		Locations map[string]Location
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	e := &Enrichment{actions: config.Actions}
	for raw, location := range config.Locations {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix != prefix.Masked() {
			return nil, fmt.Errorf("invalid location network %q", raw)
		}
		e.locations = append(e.locations, ipLocation{prefix, location})
	}
	slices.SortFunc(e.locations, func(a, b ipLocation) int { return b.Prefix.Bits() - a.Prefix.Bits() })
	return e, nil
}

// apply 按配置为摄取事件补充归属地和设备等信息。
func (e *Enrichment) apply(r *row) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(r.Payload, &fields) != nil || fields == nil {
		r.Payload, _ = redaction.JSON(r.Payload, false, true)
	} else {
		var audit map[string]json.RawMessage
		_ = json.Unmarshal(fields["audit"], &audit)
		if r.Classification != nil && audit == nil {
			audit = make(map[string]json.RawMessage)
		}
		if audit != nil {
			r.enrichAudit(e, audit)
			fields["audit"], _ = json.Marshal(audit)
		}
		encoded, _ := json.Marshal(fields)
		r.Payload, _ = redaction.JSON(encoded, r.Classification != nil || auditString(audit, "descriptionKey") != "", true)
	}
	if r.Classification != nil {
		r.attachClassification()
	}
	r.BeforeSnapshot, _ = redaction.JSON(r.BeforeSnapshot, false, true)
	r.AfterSnapshot, _ = redaction.JSON(r.AfterSnapshot, false, true)
}

// enrichAudit 补齐审计对象中支持的设备和归属地字段。
func (r *row) enrichAudit(e *Enrichment, audit map[string]json.RawMessage) {
	set := func(key string, value any) { audit[key], _ = json.Marshal(value) }
	if e != nil && r.Classification == nil {
		for _, key := range []string{rawString(r.ActionKey), auditString(audit, "descriptionKey")} {
			classification, ok := e.actions[key]
			if key == "" || !ok {
				continue
			}
			for _, field := range []struct {
				key, value string
				column     **string
			}{
				{"menuCode", classification.MenuCode, &r.MenuCode}, {"moduleCode", classification.ModuleCode, &r.ModuleCode},
			} {
				if *field.column == nil && field.value != "" && len(field.value) <= 128 {
					value := field.value
					*field.column = &value
					set(field.key, value)
				}
			}
			if description := classification.DescriptionKey; description != "" && utf8.RuneCountInString(description) <= 255 {
				set("descriptionKey", description)
			}
			break
		}
	}
	ip := auditString(audit, "clientIp")
	if ip == "" {
		ip = auditString(audit, "ip")
	}
	if addr, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil && addr.Zone() == "" {
		addr = addr.Unmap()
		set("clientIp", addr.String())
		if e != nil {
			for _, entry := range e.locations {
				if entry.Prefix.Contains(addr) {
					set("location", entry.Location)
					break
				}
			}
		}
	}
	if ua := auditString(audit, "userAgent"); ua != "" {
		device, system, browser := classifyDevice(ua)
		set("deviceType", device)
		if system != "" {
			set("operatingSystem", system)
		}
		if browser != "" {
			set("browser", browser)
		}
		delete(audit, "userAgent")
	}
}

// classifyDevice 根据 User-Agent 识别设备、系统和浏览器。
func classifyDevice(ua string) (device, system, browser string) {
	ua = strings.ToLower(ua)
	mobile := strings.Contains(ua, "mobile")
	device = "PC_WEB"
	switch {
	case strings.Contains(ua, "android"):
		system = "Android"
		if mobile || strings.Contains(ua, "chrome") {
			device = "H5"
		} else {
			device = "ANDROID"
		}
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ios"):
		system = "iOS"
		if strings.Contains(ua, "safari") || strings.Contains(ua, "crios") || strings.Contains(ua, "fxios") {
			device = "H5"
		} else {
			device = "IOS"
		}
	case strings.Contains(ua, "windows"):
		system = "Windows"
	case strings.Contains(ua, "mac os"):
		system = "macOS"
	case strings.Contains(ua, "linux"):
		system = "Linux"
	case mobile:
		device = "H5"
	}
	if strings.Contains(ua, "electron") {
		device = "PC_CLIENT"
	}
	for _, option := range []struct{ marker, name string }{
		{"edg", "Edge"}, {"opr/", "Opera"}, {"fxios", "Firefox"}, {"firefox", "Firefox"},
		{"crios", "Chrome"}, {"chrome", "Chrome"}, {"safari", "Safari"},
	} {
		if strings.Contains(ua, option.marker) {
			browser = option.name
			break
		}
	}
	return
}

// auditString 从审计 JSON 字段中读取字符串。
func auditString(fields map[string]json.RawMessage, key string) string {
	var result string
	_ = json.Unmarshal(fields[key], &result)
	return result
}

// rawString 读取可选字符串，空指针返回空字符串。
func rawString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// attachClassification 把已解析的目录分类写入审计载荷。
func (r *row) attachClassification() {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(r.Payload, &fields)
	if fields == nil {
		fields = make(map[string]json.RawMessage)
	}
	var audit map[string]json.RawMessage
	_ = json.Unmarshal(fields["audit"], &audit)
	if audit == nil {
		audit = make(map[string]json.RawMessage)
	}
	c := r.Classification
	for key, value := range map[string]string{
		"menuCode": c.MenuCode, "moduleCode": c.ModuleCode, "actionKey": c.ActionKey,
		"descriptionKey": c.DescriptionKey, "displayKey": c.DisplayKey,
	} {
		audit[key], _ = json.Marshal(value)
	}
	audit["displayRules"] = c.DisplayRules
	if len(audit["displayRules"]) == 0 {
		delete(audit, "displayRules")
	}
	fields["audit"], _ = json.Marshal(audit)
	r.Payload, _ = json.Marshal(fields)
}
