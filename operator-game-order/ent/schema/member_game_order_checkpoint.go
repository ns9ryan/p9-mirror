package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"oa.98ent.com/p9/common/entmixin"
)

// MemberGameOrderCheckpoint 定义游戏订单 Kafka 消费进度表
type MemberGameOrderCheckpoint struct {
	ent.Schema
}

// Fields 定义游戏订单 Kafka 消费进度字段
func (MemberGameOrderCheckpoint) Fields() []ent.Field {
	return []ent.Field{
		field.String("topic").
			NotEmpty().
			MaxLen(249).
			Immutable().
			Comment("游戏订单事件 Topic 名称"),

		// 同名 Topic 重建后不能沿用旧进度
		field.UUID("topic_id", uuid.UUID{}).
			Immutable().
			Comment("Kafka Topic 唯一标识"),

		field.Int32("partition").
			NonNegative().
			Immutable().
			Comment("Kafka 分区编号"),

		field.Int64("next_offset").
			NonNegative().
			Comment("下次消费的起始 Offset"),
	}
}

// Indexes 定义游戏订单 Kafka 消费进度索引
func (MemberGameOrderCheckpoint) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("topic", "partition").
			Unique().
			StorageKey("uk_member_game_order_checkpoint_topic_partition"),
	}
}

// Mixin 定义游戏订单 Kafka 消费进度公共字段
func (MemberGameOrderCheckpoint) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
	}
}

// Annotations 定义游戏订单 Kafka 消费进度数据库注解
func (MemberGameOrderCheckpoint) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("会员游戏订单 Kafka 消费进度表"),
		entsql.Annotation{
			Table: "member_game_order_checkpoint",
			Checks: map[string]string{
				"ck_member_game_order_checkpoint_topic_id":    "topic_id <> '00000000-0000-0000-0000-000000000000'::uuid",
				"ck_member_game_order_checkpoint_partition":   "partition >= 0",
				"ck_member_game_order_checkpoint_next_offset": "next_offset >= 0",
			},
		},
	}
}
