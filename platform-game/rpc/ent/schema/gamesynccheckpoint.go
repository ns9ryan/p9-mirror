package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"oa.98ent.com/p9/common/entmixin"
)

// GameSyncCheckpoint holds the schema definition for the GameSyncCheckpoint entity.
type GameSyncCheckpoint struct {
	ent.Schema
}

// Table of the GameSyncCheckpoint.
func (GameSyncCheckpoint) Table() string {
	return "game_sync_checkpoint"
}

// Fields of the GameSyncCheckpoint.
func (GameSyncCheckpoint) Fields() []ent.Field {
	return []ent.Field{
		field.String("sync_scope").Comment("同步范围"),
		field.String("checkpoint_value").Comment("检查点值"),
		field.Int64("remote_total").Comment("远程总数"),
		field.Int64("local_total").Comment("本地总数"),
		field.Int64("created_count").Comment("创建数量"),
		field.Int64("updated_count").Comment("更新数量"),
		field.Int64("deleted_count").Comment("删除数量"),
		field.Int64("failed_count").Comment("失败数量"),
		field.Int64("sync_status").Comment("同步状态"),
		field.String("last_error_message").Optional().Comment("最后错误信息"),
		field.Time("last_success_at").Comment("最后成功时间"),
		field.Time("last_sync_at").Comment("最后同步时间"),
		field.Int64("progress").Comment("同步进度"),
	}
}

func (GameSyncCheckpoint) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
	}
}

func (GameSyncCheckpoint) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                        // 启用数据库字段注释
		schema.Comment("系统游戏同步检查点表"),                     // 设置数据库表注释
		entsql.Annotation{Table: "game_sync_checkpoint"}, // 设置数据库表名
	}
}
