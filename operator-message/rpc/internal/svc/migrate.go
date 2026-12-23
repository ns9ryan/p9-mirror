package svc

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/ent/migrate"
)

// MustMigrate 启动迁移仅涉及通知Schema，最多30秒；失败停止本服务，不删旧列和索引。
func (s *ServiceContext) MustMigrate() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.DB.Schema.Create(ctx,
		migrate.WithDropColumn(false),  // 不删除已有字段。
		migrate.WithDropIndex(false),   // 不删除已有索引。
		migrate.WithForeignKeys(false), // 通知来源ID不关联其他服务表。
	)
	logx.Must(err)
}
