package svc

import (
	"context"
	"fmt"
	"time"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	entschema "entgo.io/ent/dialect/sql/schema"
	"github.com/twmb/franz-go/pkg/kmsg"

	"oa.98ent.com/p9/operator-game-order/ent"
	"oa.98ent.com/p9/operator-game-order/ent/membergameorder"
	checkpoint "oa.98ent.com/p9/operator-game-order/ent/membergameordercheckpoint"
	entmigrate "oa.98ent.com/p9/operator-game-order/ent/migrate"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// migrateOrderSchema 执行订单数据库迁移并校验消费进度
func migrateOrderSchema(ctx context.Context, db *ent.Client, client kmsg.Requestor, topic kafkaclient.TopicMetadata) error {
	var initialize bool

	// 迁移前检查订单表和消费进度表的存在状态
	checkTables := func(next entschema.Differ) entschema.Differ {
		return entschema.DiffFunc(func(current, desired *schema.Schema) ([]schema.Change, error) {
			required, err := prepareCheckpoints(ctx, current, client, topic)
			if err != nil {
				return nil, err
			}

			initialize = required

			return next.Diff(current, desired)
		})
	}

	// 首次建表和消费进度初始化共用迁移事务
	initCheckpoints := func(next entschema.Applier) entschema.Applier {
		return entschema.ApplyFunc(func(ctx context.Context, conn dialect.ExecQuerier, plan *migrate.Plan) error {
			if err := next.Apply(ctx, conn, plan); err != nil {
				return err
			}

			if !initialize {
				return nil
			}

			return insertCheckpoints(ctx, conn, topic)
		})
	}

	// 执行 Ent 自动迁移
	if err := db.Schema.Create(
		ctx, // 启动上下文

		entmigrate.WithDropColumn(false),  // 禁止自动删除字段
		entmigrate.WithDropIndex(false),   // 禁止自动删除索引
		entmigrate.WithForeignKeys(false), // 不创建数据库外键约束

		entschema.WithDiffHook(checkTables),      // 检查首次初始化条件
		entschema.WithApplyHook(initCheckpoints), // 同事务初始化消费进度
	); err != nil {
		return fmt.Errorf("migrate game order schema: %w", err)
	}

	// 数据库结构未发生变化时也必须校验已有消费进度
	records, err := db.MemberGameOrderCheckpoint.Query().
		Order(checkpoint.ByPartition()).
		All(ctx)
	if err != nil {
		return fmt.Errorf("load game order checkpoints: %w", err)
	}

	return validateCheckpoints(topic, records)
}

// prepareCheckpoints 判断本次迁移是否需要初始化消费进度
func prepareCheckpoints(ctx context.Context, current *schema.Schema, client kmsg.Requestor, topic kafkaclient.TopicMetadata) (bool, error) {
	_, orderTableExists := current.Table(membergameorder.Table)
	_, checkpointTableExists := current.Table(checkpoint.Table)

	// 仅存在一张表时可能发生过误删, 禁止自动重建
	if orderTableExists != checkpointTableExists {
		return false, fmt.Errorf(
			"game order table state mismatch: %s=%t, %s=%t",
			membergameorder.Table,
			orderTableExists,
			checkpoint.Table,
			checkpointTableExists,
		)
	}

	// 正常重启保留已有消费进度
	if orderTableExists {
		return false, nil
	}

	// 首次建表前检查 Kafka 是否已有历史消息
	checkCtx, cancel := context.WithTimeout(ctx, topicCheckTimeout)
	defer cancel()

	offsets, err := kafkaclient.LoadPartitionOffsets(checkCtx, client, topic)
	if err != nil {
		return false, fmt.Errorf("check initial game order offsets: %w", err)
	}

	// 只有所有分区的起止位置均为 0 时才允许自动初始化
	for partitionID, offset := range offsets {
		if offset.LogStartOffset != 0 || offset.HighWatermark != 0 {
			return false, fmt.Errorf(
				"cannot initialize checkpoints for topic %q partition %d: start=%d, end=%d",
				topic.Name,
				partitionID,
				offset.LogStartOffset,
				offset.HighWatermark,
			)
		}
	}

	return true, nil
}

// insertCheckpoints 在 Ent 迁移事务中批量初始化全部分区的消费进度
func insertCheckpoints(ctx context.Context, conn dialect.ExecQuerier, topic kafkaclient.TopicMetadata) error {
	now := time.Now()

	// 使用 Ent SQL Builder 构造批量插入语句
	insert := entsql.Dialect(dialect.Postgres).
		Insert(checkpoint.Table).
		Columns(
			checkpoint.FieldCreatedAt,  // 创建时间
			checkpoint.FieldUpdatedAt,  // 更新时间
			checkpoint.FieldTopic,      // Topic 名称
			checkpoint.FieldTopicID,    // Topic 唯一标识
			checkpoint.FieldPartition,  // 分区编号
			checkpoint.FieldNextOffset, // 下次消费的起始 Offset
		)

	for partitionID := range topic.PartitionCount {
		insert.Values(
			now,                // 创建时间
			now,                // 更新时间
			topic.Name,         // Topic 名称
			topic.ID,           // Topic 唯一标识
			int32(partitionID), // 分区编号
			int64(0),           // 首次从 Offset 0 开始消费
		)
	}

	query, args, err := insert.QueryErr()
	if err != nil {
		return fmt.Errorf("build game order checkpoint insert: %w", err)
	}

	// 必须使用迁移事务提供的连接
	var result entsql.Result
	if err := conn.Exec(ctx, query, args, &result); err != nil {
		return fmt.Errorf("insert game order checkpoints: %w", err)
	}

	// 确认全部分区均已初始化
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get inserted checkpoint count: %w", err)
	}

	if affected != int64(topic.PartitionCount) {
		return fmt.Errorf(
			"game order checkpoint insert count mismatch: expected %d, got %d",
			topic.PartitionCount,
			affected,
		)
	}

	return nil
}

// validateCheckpoints 校验按分区编号升序排列的消费进度
func validateCheckpoints(topic kafkaclient.TopicMetadata, records []*ent.MemberGameOrderCheckpoint) error {
	// 一个订单数据域只对应一个 Topic
	if len(records) != topic.PartitionCount {
		return fmt.Errorf(
			"game order checkpoint count mismatch for topic %q: expected %d, got %d",
			topic.Name,
			topic.PartitionCount,
			len(records),
		)
	}

	for partitionID, record := range records {
		// 防止错误配置或同名 Topic 重建后沿用旧进度
		if record.Topic != topic.Name {
			return fmt.Errorf("game order checkpoint topic mismatch: expected %q, got %q", topic.Name, record.Topic)
		}

		if record.TopicID != topic.ID {
			return fmt.Errorf(
				"game order checkpoint topic ID mismatch for topic %q: expected %s, got %s",
				topic.Name,
				topic.ID,
				record.TopicID,
			)
		}

		// 查询结果已按分区编号排序, 编号必须从 0 开始连续
		if record.Partition != int32(partitionID) {
			return fmt.Errorf(
				"game order checkpoint partition mismatch for topic %q: expected %d, got %d",
				topic.Name,
				partitionID,
				record.Partition,
			)
		}

		if record.NextOffset < 0 {
			return fmt.Errorf(
				"game order checkpoint invalid offset for topic %q partition %d: %d",
				topic.Name,
				partitionID,
				record.NextOffset,
			)
		}
	}

	return nil
}
