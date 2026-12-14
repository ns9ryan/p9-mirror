package schema

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-crm/ent/intercept"
)

// MemberDepositOrderAudit 定义存款订单审核记录表结构。
type MemberDepositOrderAudit struct {
	ent.Schema
}

// Fields 定义存款订单审核记录表字段
func (MemberDepositOrderAudit) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("order_id").
			Comment("关联的存款订单ID"),

		field.Int8("action").
			SchemaType(map[string]string{
				dialect.Postgres: "smallint",
			}).
			Comment("操作类型 1=approve 2=reject 3=freeze 4=unfreeze"),

		field.Int8("stage").
			SchemaType(map[string]string{
				dialect.Postgres: "smallint",
			}).
			Comment("审核阶段 1=一审 2=二审 0=非审核操作(冻结/解冻)"),

		field.Int8("audit_utype").
			Optional().
			SchemaType(map[string]string{
				dialect.Postgres: "smallint",
			}).
			Comment("审核用户类型"),

		field.Int64("audit_uid").
			Optional().
			Comment("审核用户ID"),

		field.Time("audit_at").
			Optional().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)",
			}).
			Comment("审核时间"),

		field.String("audit_ip").
			Optional().
			SchemaType(map[string]string{
				dialect.Postgres: "inet",
			}).
			Comment("审核IP"),

		field.Text("audit_notes").
			Optional().
			Comment("审核备注"),

		field.String("audit_username").
			Optional().
			MaxLen(64).
			Comment("审核人用户名，approve/reject 时从 claims 写入"),
	}
}

// Indexes 定义存款订单审核记录表索引
func (MemberDepositOrderAudit) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("order_id").
			StorageKey("idx_member_deposit_order_audit_order_id"),
	}
}

// Mixin 定义存款订单审核记录表公共字段
func (MemberDepositOrderAudit) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.OperatorCodeNotNullMixin{},
	}
}

// Interceptors 定义存款订单审核记录表查询隔离
func (MemberDepositOrderAudit) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		intercept.TraverseFunc(func(ctx context.Context, q intercept.Query) error {
			entmixin.FilterOperatorCode(ctx, q)
			return nil
		}),
	}
}

// Annotations 定义存款订单审核记录表数据库注解
func (MemberDepositOrderAudit) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("存款订单审核记录表"),
		entsql.Annotation{
			Table: "member_deposit_order_audit",
		},
	}
}
