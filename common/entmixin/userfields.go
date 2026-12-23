package entmixin

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/mixin"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
)

// UserFieldsMixin 包含操作员信息字段（user_code 和 user_name）
// 自动在创建和更新时设置用户信息
type UserFieldsMixin struct{ mixin.Schema }

func (UserFieldsMixin) Fields() []ent.Field {
	return []ent.Field{
		field.String("user_code").
			MaxLen(64).
			Default("").
			Comment("操作员代码"),
		field.String("user_name").
			MaxLen(64).
			Default("-").
			Comment("操作员名称"),
	}
}

// Hooks 自动设置用户字段
func (UserFieldsMixin) Hooks() []ent.Hook {
	return []ent.Hook{
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
				// 只处理创建和更新操作
				if !m.Op().Is(ent.OpCreate | ent.OpUpdate | ent.OpUpdateOne) {
					return next.Mutate(ctx, m)
				}
				logger := logx.WithContext(ctx)
				// 从 context 中获取用户信息
				claim := ctxdata.ClaimsFromCtx(ctx)
				if claim == nil {
					logger.Errorf("[UserFieldsMixin] 从Context中获取用户信息失败")
					return next.Mutate(ctx, m)
				}

				// 安全地设置 user_code 字段（仅当字段未显式设置时）
				if claim.UserCode != "" {
					if _, exists := m.Field("user_code"); !exists {
						if err := m.SetField("user_code", claim.UserCode); err != nil {
							logger.Errorf("[UserFieldsMixin] 设置user_code字段失败: %v", err)
						}
					}
				}

				// 安全地设置 user_name 字段（仅当字段未显式设置时）
				if claim.Username != "" {
					if _, exists := m.Field("user_name"); !exists {
						if err := m.SetField("user_name", claim.Username); err != nil {
							logger.Errorf("[UserFieldsMixin] 设置user_name字段失败: %v", err)
						}
					}
				}

				return next.Mutate(ctx, m)
			})
		},
	}
}
