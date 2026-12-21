package query

import "context"

type EventLister interface {
	List(context.Context, Filter) (Page, error)
}

type FallbackLister struct {
	Postgres EventLister
	Doris    EventLister
}

// List 为同一组筛选条件选择一个数据源，分页结果均从该库读取。
func (l FallbackLister) List(ctx context.Context, filter Filter) (Page, error) {
	page, err := l.Postgres.List(ctx, filter)
	if err != nil || len(page.Items) != 0 {
		return page, err
	}
	// PostgreSQL 的空页可能来自页码越界。查第一页确认完全无匹配后再回退 Doris。
	if filter.Page > 1 {
		first := filter
		first.Page, first.Size = 1, 1
		probe, err := l.Postgres.List(ctx, first)
		if err != nil {
			return Page{}, err
		}
		if len(probe.Items) != 0 {
			return page, nil
		}
	}
	return l.Doris.List(ctx, filter)
}
