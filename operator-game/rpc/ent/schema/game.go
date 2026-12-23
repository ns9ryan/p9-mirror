package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-game/rpc/ent/intercept"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

// Game holds the schema definition for the Game entity.
type Game struct {
	ent.Schema
}

// Table of the Game.
func (Game) Table() string {
	return "game"
}

// Fields of the Game.
func (Game) Fields() []ent.Field {
	return []ent.Field{
		field.String("game_code").
			NotEmpty().
			MaxLen(64).
			Comment("游戏唯一编码"),
		field.String("category_code").
			MaxLen(64).
			Comment("游戏分类编码").
			Optional(),
		field.String("provider_code").
			MaxLen(64).
			Comment("游戏提供商编码").
			Optional(),
		field.String("channel_code").
			MaxLen(64).
			Comment("渠道编码").
			Optional(),
		field.JSON("currency_list", []string{}).
			Comment("游戏支持的货币列表").
			Optional(),
		field.JSON("tag_list", []*operator_game.GameTag{}).
			Default([]*operator_game.GameTag{}).
			Comment("游戏标签列表").
			Optional(), // 临时字段，后续可能会改为独立表
		field.String("provider_key").
			MaxLen(64).
			Comment("游戏提供商Key").
			Optional(),
		field.String("name").
			MaxLen(128).
			Comment("游戏名称").
			Optional(),
		field.String("image_url").
			MaxLen(256).
			Comment("游戏图片URL").
			Optional(),
		field.Int64("sort_no").
			Comment("排序号"),
		field.Bool("supports_embed").
			Comment("是否支持嵌入"),
		field.Bool("supports_redirect").
			Comment("是否支持重定向"),
		field.Int64("status").
			Default(1).
			Range(1, 2).
			Comment("状态 1-启用，2-禁用"),
	}
}

func (Game) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Interceptors 定义游戏表查询隔离
func (Game) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// // OperatorCodeInterceptor is an interceptor for filtering by operator_code.
// var OperatorCodeInterceptor = ent.TraverseFunc(func(ctx context.Context, q ent.Query) error {
// 	logx.Infof("entering OperatorCodeInterceptor")
// 	// w, ok := q.(entmixin.Query)
// 	// if !ok {
// 	// 	logx.Infof("query is not of type entmixin.Query, skipping operator_code filter")
// 	// 	return nil
// 	// }
// 	code := ctxdata.OperatorCodeFromCtx(ctx)
// 	logx.Infof("operator_code from context: %s", code)
// 	q.WhereP(operatorCodeWhere(code))
// 	return nil
// })

// func operatorCodeWhere(code string) func(*sql.Selector) {
// 	return func(s *sql.Selector) {
// 		if code == "" {
// 			logx.Infof("operator_code is empty, applying IS NULL filter")
// 			s.Where(sql.IsNull(s.C("operator_code")))
// 			return
// 		}
// 		s.Where(sql.EQ(s.C("operator_code"), code))
// 	}
// }

// Indexes of the Game.
func (Game) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "game_code").Unique(),
	}
}

func (Game) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),        // 启用数据库字段注释
		schema.Comment("分站游戏表"),          // 设置数据库表注释
		entsql.Annotation{Table: "game"}, // 设置数据库表名
	}
}
