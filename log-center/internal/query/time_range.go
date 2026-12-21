package query

import (
	"context"
	"time"
)

// AuditList 为未指定时间范围的列表请求补齐默认查询区间。
type AuditList struct {
	Store EventLister
}

func (l AuditList) List(ctx context.Context, filter Filter) (Page, error) {
	filter, _ = listTimeRange(filter, time.Now())
	return l.Store.List(ctx, filter)
}

var auditCalendar = time.FixedZone("UTC+08:00", 8*60*60)

func listTimeRange(filter Filter, now time.Time) (Filter, time.Time) {
	local := now.In(auditCalendar)
	month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, auditCalendar)
	start := month.AddDate(0, -2, 0).UTC()
	if filter.From.IsZero() && filter.To.IsZero() {
		filter.From, filter.To = start, now.UTC().Truncate(time.Millisecond)
	}
	return filter, start
}
