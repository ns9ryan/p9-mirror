package dao

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/game"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameDAO struct {
	db *ent.Client
}

func NewGameDAO(db *ent.Client) *GameDAO {
	return &GameDAO{db: db}
}

// GetGameByID 根据ID获取游戏
func (d *GameDAO) GetGameByID(ctx context.Context, id int64) (*ent.Game, error) {
	return d.db.Game.Get(ctx, id)
}

// GetGameByCode 根据游戏code获取游戏
func (d *GameDAO) GetGameByCode(ctx context.Context, gameCode string) (*ent.Game, error) {
	return d.db.Game.Query().Where(game.GameCodeEQ(gameCode)).Only(ctx)
}

// GetGameList 获取游戏列表
func (d *GameDAO) GetGameList(ctx context.Context, in *operator_game.GetGameListRequest) ([]*ent.Game, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	query := d.db.Game.Query()

	if in.GameCode != "" {
		query = query.Where(game.GameCodeEQ(in.GameCode))
	}
	if in.Name != "" {
		query = query.Where(game.NameContains(in.Name))
	}
	if in.CategoryCode != "" {
		query = query.Where(game.CategoryCodeEQ(in.CategoryCode))
	}
	if in.ProviderCode != "" {
		query = query.Where(game.ProviderCodeEQ(in.ProviderCode))
	}
	if in.ChannelCode != "" {
		query = query.Where(game.ChannelCodeEQ(in.ChannelCode))
	}
	if in.Status > 0 {
		query = query.Where(game.StatusEQ(int64(in.Status)))
	}
	// 标签过滤：指定多个标签，命中任意一个即可
	if len(in.TagIdList) > 0 {
		predicates := make([]*sql.Predicate, 0, len(in.TagIdList))

		for _, tagID := range in.TagIdList {
			predicates = append(predicates, sql.P(func(b *sql.Builder) {
				b.WriteString("tag_list @> ")
				b.Arg(fmt.Sprintf(`[{"id":%d}]`, tagID))
				b.WriteString("::jsonb")
			}))
		}

		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.Or(predicates...))
		})
	}

	return query.
		Offset(int((page - 1) * pageSize)).
		Limit(int(pageSize)).
		Order(ent.Asc(game.FieldSortNo)).
		All(ctx)
}

// CountGameList 获取游戏列表总数
func (d *GameDAO) CountGameList(ctx context.Context, in *operator_game.GetGameListRequest) (int, error) {
	query := d.db.Game.Query()

	if in.GameCode != "" {
		query = query.Where(game.GameCodeEQ(in.GameCode))
	}
	if in.Name != "" {
		query = query.Where(game.NameContains(in.Name))
	}
	if in.CategoryCode != "" {
		query = query.Where(game.CategoryCodeEQ(in.CategoryCode))
	}
	if in.ProviderCode != "" {
		query = query.Where(game.ProviderCodeEQ(in.ProviderCode))
	}
	if in.ChannelCode != "" {
		query = query.Where(game.ChannelCodeEQ(in.ChannelCode))
	}
	if in.Status > 0 {
		query = query.Where(game.StatusEQ(int64(in.Status)))
	}
	// 标签过滤：指定多个标签，命中任意一个即可
	if len(in.TagIdList) > 0 {
		predicates := make([]*sql.Predicate, 0, len(in.TagIdList))

		for _, tagID := range in.TagIdList {
			predicates = append(predicates, sql.P(func(b *sql.Builder) {
				b.WriteString("tag_list @> ")
				b.Arg(fmt.Sprintf(`[{"id":%d}]`, tagID))
				b.WriteString("::jsonb")
			}))
		}

		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.Or(predicates...))
		})
	}

	count, err := query.Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count games failed: %w", err)
	}
	return count, nil
}

// UpdateGame 更新游戏
func (d *GameDAO) UpdateGame(ctx context.Context, id int64, name string, sortNo, status int64) (*ent.Game, error) {
	updater := d.db.Game.UpdateOneID(id)

	if name != "" {
		updater = updater.SetName(name)
	}
	if sortNo > 0 {
		updater = updater.SetSortNo(sortNo)
	}
	if status > 0 {
		updater = updater.SetStatus(status)
	}

	g, err := updater.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game failed: %w", err)
	}
	return g, nil
}

// CreateGame 创建游戏
func (d *GameDAO) CreateGame(ctx context.Context, gameCode string, providerKey string, categoryCode, providerCode string, channelCode string,
	name, imageURL *string, sortNo int64, supportsEmbed, supportsRedirect bool, status int64, currencyCodeList []string, tagList []*operator_game.GameTag) (*ent.Game, error) {

	creator := d.db.Game.Create().
		SetGameCode(gameCode).
		SetCategoryCode(categoryCode).
		SetProviderCode(providerCode).
		SetChannelCode(channelCode).
		SetProviderKey(providerKey).
		SetSortNo(sortNo).
		SetSupportsEmbed(supportsEmbed).
		SetSupportsRedirect(supportsRedirect).
		SetStatus(status).
		SetCurrencyList(currencyCodeList).
		SetTagList(tagList)

	if name != nil && *name != "" {
		creator = creator.SetName(*name)
	}
	if imageURL != nil && *imageURL != "" {
		creator = creator.SetImageURL(*imageURL)
	}

	g, err := creator.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("create game failed: %w", err)
	}
	return g, nil
}

// GetOrUpdateGame 获取或更新游戏（更新除了sortNo和status之外的所有字段）
func (d *GameDAO) GetOrUpdateGame(ctx context.Context, gameCode string, providerKey string, categoryCode, providerCode string, channelCode string,
	name, imageURL *string, sortNo int64, supportsEmbed, supportsRedirect bool, status int64, currencyCodeList []string, tagList []*operator_game.GameTag) (*ent.Game, error) {

	// 先查询是否存在
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	logx.Debugf("[游戏查询] 查询条件: game_code=%s, operator_code=%s", gameCode, opCode)
	g, err := d.db.Game.Query().
		Where(game.GameCodeEQ(gameCode)).
		First(ctx)
	if err == nil && g != nil {
		logx.Debugf("游戏 %s (ID %d, operator_code=%s), 已存在，准备更新", gameCode, g.ID, g.OperatorCode)
		// 存在则更新其他字段（除了sortNo和status）
		updater := d.db.Game.UpdateOneID(g.ID).
			SetProviderKey(providerKey).
			SetCategoryCode(categoryCode).
			SetProviderCode(providerCode).
			SetChannelCode(channelCode).
			SetSupportsEmbed(supportsEmbed).
			SetSupportsRedirect(supportsRedirect).
			SetTagList(tagList)

		if name != nil && *name != "" {
			updater = updater.SetName(*name)
		}
		if imageURL != nil && *imageURL != "" {
			updater = updater.SetImageURL(*imageURL)
		}

		updater = updater.SetCurrencyList(currencyCodeList)

		result, err := updater.Save(ctx)
		if err != nil {
			logx.Errorf("游戏更新失败: code=%s, id=%d, operator_code=%s, err=%v", gameCode, g.ID, g.OperatorCode, err)
			return nil, fmt.Errorf("update game failed: %w", err)
		}
		logx.Infof("游戏更新成功: code=%s, id=%d, operator_code=%s", gameCode, result.ID, result.OperatorCode)
		return result, nil
	}
	logx.Debugf("游戏 %s 不存在，创建新的", gameCode)

	// 不存在则创建新的
	return d.CreateGame(ctx, gameCode, providerKey, categoryCode, providerCode, channelCode, name, imageURL, sortNo, supportsEmbed, supportsRedirect, status, currencyCodeList, tagList)
}

// DeleteGameNotIn 删除不在给定编码集合中的游戏
func (d *GameDAO) DeleteGameNotIn(ctx context.Context, gameCodeSet map[string]bool) (int, error) {
	// 查询该分站的所有游戏
	games, err := d.db.Game.Query().
		Select(game.FieldID, game.FieldGameCode).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query games failed: %w", err)
	}
	logx.Infof("当前游戏数量: %d", len(games))

	// 找出需要删除的游戏
	var idsToDelete []int64
	for _, g := range games {
		if !gameCodeSet[g.GameCode] {
			idsToDelete = append(idsToDelete, g.ID)
		}
	}

	// 删除
	if len(idsToDelete) == 0 {
		return 0, nil
	}

	count, err := d.db.Game.Delete().
		Where(game.IDIn(idsToDelete...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete games failed: %w", err)
	}

	return count, nil
}

func (d *GameDAO) CountGameByChannel(ctx context.Context, channelCode string) (int, error) {
	return d.db.Game.Query().
		Where(game.ChannelCodeEQ(channelCode)).
		Count(ctx)
}

// GetGameByMinSortNo 获取 sort_no 最小的游戏记录
func (d *GameDAO) GetGameByMinSortNo(ctx context.Context) (*ent.Game, error) {
	return d.db.Game.Query().
		Order(ent.Asc(game.FieldSortNo)).
		First(ctx)
}

// GetAllGameList 获取所有游戏列表（按 sort_no 升序）
func (d *GameDAO) GetAllGameList(ctx context.Context) ([]*ent.Game, error) {
	return d.db.Game.Query().
		Order(ent.Asc(game.FieldSortNo)).
		All(ctx)
}

// GetGamesBySortNoRange 根据排序号区间获取未删除的游戏。
func (d *GameDAO) GetGamesBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.Game, error) {
	games, err := d.db.Game.Query().
		Where(
			game.SortNoGTE(minSortNo),
			game.SortNoLTE(maxSortNo),
		).
		Order(game.BySortNo()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query games by sort no range failed: %w", err)
	}
	return games, nil
}

// UpdateGameSortNo 更新指定游戏的排序号及更新时间。
func (d *GameDAO) UpdateGameSortNo(ctx context.Context, id int64, sortNo int64) (*ent.Game, error) {
	updated, err := d.db.Game.UpdateOneID(id).
		SetSortNo(sortNo).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game sort no failed: id=%d, sort_no=%d: %w", id, sortNo, err)
	}
	return updated, nil
}
