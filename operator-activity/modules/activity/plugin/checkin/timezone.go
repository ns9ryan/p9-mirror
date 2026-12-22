package checkin

import (
	"context"
	"time"

	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// TimeZoneLoader 时区加载接口（由 CrmServ 实现）
type TimeZoneLoader interface {
	LoadOpBaseInfo(ctx context.Context) (*types.OpBaseInfo, error)
}

// LoadTimeZone 从分站配置加载时区；失败或未配置时返回 UTC 兜底
func LoadTimeZone(ctx context.Context, loader TimeZoneLoader) *time.Location {
	if loader == nil {
		return time.UTC
	}
	info, err := loader.LoadOpBaseInfo(ctx)
	if err != nil || info == nil || info.TimeZone == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(info.TimeZone)
	if err != nil {
		// 时区解析失败（如 "Asia/Shanghai" 写错了），兜底 UTC
		return time.UTC
	}
	return loc
}

// ParseTimeZone 解析时区字符串为 *time.Location；失败时返回 UTC
func ParseTimeZone(tzCode string) *time.Location {
	if tzCode == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tzCode)
	if err != nil {
		return time.UTC
	}
	return loc
}
