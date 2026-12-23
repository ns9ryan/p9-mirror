package dao

import (
	"context"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/game"
	"oa.98ent.com/p9/platform-game/rpc/ent/gametagrelation"
)

type GameDAO struct {
	db *ent.Client
}

func NewGameDAO(db *ent.Client) *GameDAO {
	return &GameDAO{
		db: db,
	}
}

// GetGameByID 根据ID获取游戏
func (d *GameDAO) GetGameByID(ctx context.Context, id int64) (*ent.Game, error) {
	return d.db.Game.Query().
		Where(game.IDEQ(id)).
		Where(game.DeletedAtIsNil()).
		Only(ctx)
}

// GetGameList 获取游戏列表
func (d *GameDAO) GetGameList(ctx context.Context, isDeleted int32, name string, status int32, gameCode string, providerCode, categoryCode, channelCode string, tagIDList []int64, offset, limit int64) ([]*ent.Game, int, error) {
	logx.Infof("[DAO GameList] params: isDeleted=%d, name=%s, status=%d, gameCode=%s, providerCode=%s, categoryCode=%s, channelCode=%s, tagIDList=%v, offset=%d, limit=%d",
		isDeleted, name, status, gameCode, providerCode, categoryCode, channelCode, tagIDList, offset, limit)

	query := d.db.Game.Query()

	// 处理软删除条件
	if isDeleted == 0 {
		query = query.Where(game.DeletedAtIsNil())
		logx.Infof("[DAO GameList] apply filter: DeletedAtIsNil")
	} else if isDeleted == 1 {
		query = query.Where(game.DeletedAtNotNil())
		logx.Infof("[DAO GameList] apply filter: DeletedAtNotNil")
	} else {
		logx.Infof("[DAO GameList] no soft delete filter (isDeleted=%d)", isDeleted)
	}

	if providerCode != "" {
		query = query.Where(game.ProviderCodeEQ(providerCode))
		logx.Infof("[DAO GameList] apply filter: providerCode=%s", providerCode)
	}
	if categoryCode != "" {
		query = query.Where(game.CategoryCodeEQ(categoryCode))
		logx.Infof("[DAO GameList] apply filter: categoryCode=%s", categoryCode)
	}
	if channelCode != "" {
		query = query.Where(game.ChannelCodeEQ(channelCode))
		logx.Infof("[DAO GameList] apply filter: channelCode=%s", channelCode)
	}
	if name != "" {
		query = query.Where(game.NameContains(name))
		logx.Infof("[DAO GameList] apply filter: name contains %s", name)
	}
	if status > 0 {
		query = query.Where(game.StatusEQ(int64(status)))
		logx.Infof("[DAO GameList] apply filter: status=%d", status)
	}

	if gameCode != "" {
		query = query.Where(game.GameCodeContains(gameCode))
		logx.Infof("[DAO GameList] apply filter: gameCode contains %s", gameCode)
	}

	// 处理标签筛选（AND逻辑：游戏必须关联所有指定标签）
	if len(tagIDList) > 0 {
		gameCodes, err := d.getGameCodesByTagIDs(ctx, tagIDList)
		if err != nil {
			logx.Errorf("[DAO GameList] get game codes by tag IDs failed: %v", err)
			return nil, 0, fmt.Errorf("get game codes by tag IDs failed: %w", err)
		}
		if len(gameCodes) == 0 {
			logx.Infof("[DAO GameList] no games found for tag IDs: %v", tagIDList)
			return []*ent.Game{}, 0, nil
		}
		query = query.Where(game.GameCodeIn(gameCodes...))
		logx.Infof("[DAO GameList] apply filter: tags=%v, filtered game count=%d", tagIDList, len(gameCodes))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		logx.Errorf("[DAO GameList] count failed: %v", err)
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}
	logx.Infof("[DAO GameList] total count result: %d", total)

	// 获取分页数据
	games, err := query.
		Order(
			game.BySortNo(),
			game.ByID(),
		).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		logx.Errorf("[DAO GameList] query failed: %v", err)
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	logx.Infof("[DAO GameList] query result: data_count=%d, total=%d", len(games), total)

	return games, total, nil
}

func (d *GameDAO) GetAllGame(ctx context.Context, providerCode, categoryCode, channelCode string) ([]*ent.Game, error) {
	query := d.db.Game.Query()

	if providerCode != "" {
		query = query.Where(game.ProviderCodeEQ(providerCode))
	}
	if categoryCode != "" {
		query = query.Where(game.CategoryCodeEQ(categoryCode))
	}
	if channelCode != "" {
		query = query.Where(game.ChannelCodeEQ(channelCode))
	}

	// 获取分页数据
	games, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	return games, nil
}

func (d *GameDAO) GetAllGames(ctx context.Context) ([]*ent.Game, error) {
	games, err := d.db.Game.Query().
		Where(game.DeletedAtIsNil()).
		Order(
			game.BySortNo(),
			game.ByID(),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	return games, nil
}

// UpdateGame 更新游戏
func (d *GameDAO) UpdateGame(ctx context.Context, id int64, updates map[string]interface{}) (*ent.Game, error) {
	update := d.db.Game.UpdateOneID(id)

	// 动态应用更新
	for key, value := range updates {
		switch key {
		case "sort_no":
			if val, ok := value.(int64); ok {
				update = update.SetSortNo(val)
			}
		case "status":
			if val, ok := value.(int64); ok {
				update = update.SetStatus(val)
			}
		case "deleted_at":
			if val, ok := value.(time.Time); ok {
				update = update.SetDeletedAt(val)
			}
		}
	}

	return update.Save(ctx)
}

func (d *GameDAO) BatchCreateGame(ctx context.Context, items []*ent.GameCreate) ([]*ent.Game, error) {
	if len(items) == 0 {
		return []*ent.Game{}, nil
	}

	records, err := d.db.Game.CreateBulk(items...).Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("batch create failed: %w", err)
	}
	return records, nil
}

// GameExtInfo 游戏扩展信息
type GameExtInfo struct {
	CategoryCode string `json:"category_code"`
	ProviderCode string `json:"provider_code"`
	ChannelCode  string `json:"channel_code"`
}

// GetGameExtInfo 获取游戏的扩展信息
func (d *GameDAO) GetGameExtraInfo(ctx context.Context, gameRecord *ent.Game) (*GameExtInfo, error) {
	ext := &GameExtInfo{}
	ext.CategoryCode = gameRecord.CategoryCode
	ext.ProviderCode = gameRecord.ProviderCode
	ext.ChannelCode = gameRecord.ChannelCode
	return ext, nil
}

func (d *GameDAO) ExistByCode(ctx context.Context, code string) (bool, error) {
	count, err := d.db.Game.Query().
		Where(game.GameCodeEQ(code)).
		Where(game.DeletedAtIsNil()).
		Count(ctx)
	if err != nil {
		return false, fmt.Errorf("check game existence by code failed: %w", err)
	}
	return count > 0, nil
}

func (d *GameDAO) GetGameByCode(ctx context.Context, code string) (*ent.Game, error) {
	return d.db.Game.Query().
		Where(game.GameCodeEQ(code)).
		Where(game.DeletedAtIsNil()).
		Only(ctx)
}

// GetGamesByCodes 批量根据 game_code 获取游戏（仅未删除）
func (d *GameDAO) GetGamesByCodes(ctx context.Context, gameCodes []string) ([]*ent.Game, error) {
	if len(gameCodes) == 0 {
		return []*ent.Game{}, nil
	}

	games, err := d.db.Game.Query().
		Where(game.GameCodeIn(gameCodes...)).
		Where(game.DeletedAtIsNil()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query games by codes failed: %w", err)
	}

	return games, nil
}

// GetPublishedGameList 获取已发布的游戏列表（供分站同步）
func (d *GameDAO) GetPublishedGameList(ctx context.Context, gameCodes []string, offset, limit int64) ([]*ent.Game, int, error) {
	if len(gameCodes) == 0 {
		return []*ent.Game{}, 0, nil
	}

	query := d.db.Game.Query().
		Where(game.GameCodeIn(gameCodes...)).
		Where(game.DeletedAtIsNil()).
		Where(game.StatusEQ(1))

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	games, err := query.
		Order(game.BySortNo(), game.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return games, total, nil
}

// getGameCodesByTagIDs 根据标签ID列表获取游戏代码（Or逻辑：游戏只需关联任意指定标签）
func (d *GameDAO) getGameCodesByTagIDs(ctx context.Context, tagIDs []int64) ([]string, error) {
	if len(tagIDs) == 0 {
		return []string{}, nil
	}

	// 查询所有指定标签的游戏关联关系
	relations, err := d.db.GameTagRelation.Query().
		Where(gametagrelation.TagIDIn(tagIDs...)).
		All(ctx)
	if err != nil {
		logx.Errorf("[DAO getGameCodesByTagIDs] query game tag relations failed: %v", err)
		return nil, fmt.Errorf("query game tag relations failed: %w", err)
	}

	if len(relations) == 0 {
		logx.Infof("[DAO getGameCodesByTagIDs] no relations found for tag IDs: %v", tagIDs)
		return []string{}, nil
	}

	// 使用 map 统计每个游戏代码出现的次数
	gameCodeCount := make(map[string]int)
	for _, relation := range relations {
		gameCodeCount[relation.GameCode]++
	}

	// 将所有出现过的游戏代码加入结果列表（即关联任意指定标签的游戏代码）
	var result []string
	for gameCode := range gameCodeCount {
		result = append(result, gameCode)
	}

	logx.Infof("[DAO getGameCodesByTagIDs] found %d games for %d tags", len(result), len(tagIDs))
	return result, nil
}

// GetGameByMinSortNo 获取sort_no最小的游戏
func (d *GameDAO) GetGameByMinSortNo(ctx context.Context) (*ent.Game, error) {
	return d.db.Game.Query().
		Where(game.DeletedAtIsNil()).
		Order(ent.Asc(game.FieldSortNo)).
		First(ctx)
}

// GetGamesBySortNoRange 根据排序号区间获取未删除的游戏。
func (d *GameDAO) GetGamesBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.Game, error) {
	games, err := d.db.Game.Query().
		Where(
			game.SortNoGTE(minSortNo),
			game.SortNoLTE(maxSortNo),
			game.DeletedAtIsNil(),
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
