package svc

import (
	"context"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/platform-message/rpc/ent/migrate"
)

// MustMigrate 启动时创建或更新通知表；迁移失败则停止启动，不初始化业务数据。
func (s *ServiceContext) MustMigrate() {
	// 最多等待 30 秒，不删除已有列和索引，仅处理本服务 Schema 中的两张表。
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.DB.Schema.Create(
		ctx,
		migrate.WithForeignKeys(true), // 保留投递记录到通知表的外键。
		migrate.WithDropColumn(false), // 不删除已有列。
		migrate.WithDropIndex(false),  // 不删除已有索引。
	)
	if err != nil {
		logx.Must(fmt.Errorf("迁移通知表失败: %w", err))
	}
}
