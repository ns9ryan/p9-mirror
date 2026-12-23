package sender

import (
	"time"

	"oa.98ent.com/p9/platform-message/rpc/ent"
)

// deliveryNext 发送和回执查询共用退避：已开始提交的过期通知每5分钟核对原结果。
func deliveryNext(row *ent.NoticeDelivery, delay time.Duration) time.Time {
	now := time.Now().UTC()     // 下次发送或回执查询的UTC基准时刻。
	content := row.Edges.Notice // 批次查询只预取有效期，不加载正文。
	if content != nil && content.ExpiresAt != nil && !content.ExpiresAt.After(now) &&
		(row.AttemptCount > 0 || row.Status == 1) {
		delay = 5 * time.Minute
	}
	return now.Add(delay)
}
