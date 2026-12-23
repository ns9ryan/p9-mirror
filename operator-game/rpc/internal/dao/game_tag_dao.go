package dao

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/gametag"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameTagDAO struct {
	db *ent.Client
}

func NewGameTagDAO(db *ent.Client) *GameTagDAO {
	return &GameTagDAO{db: db}
}

// GetGameTagByID 根据ID获取游戏标签
func (d *GameTagDAO) GetGameTagByID(ctx context.Context, id int64) (*ent.GameTag, error) {
	return d.db.GameTag.Get(ctx, id)
}

// GetGameTagList 获取游戏标签列表
func (d *GameTagDAO) GetGameTagList(ctx context.Context, in *operator_game.GetGameTagListRequest) ([]*ent.GameTag, int, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize
	query := d.db.GameTag.Query()

	// 应用过滤条件
	if in.Name != "" {
		query = query.Where(gametag.NameContains(in.Name))
	}
	if in.Status > 0 {
		query = query.Where(gametag.StatusEQ(int64(in.Status)))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	result, err := query.
		Offset(int(offset)).
		Limit(int(pageSize)).
		Order(ent.Asc(gametag.FieldSortNo)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}
	return result, total, nil
}

// GetOrUpdateGameTag 根据ID获取或更新游戏标签
func (d *GameTagDAO) GetOrUpdateGameTag(ctx context.Context, tagID int64, name string, nameI18N map[string]string, status int64, sortNo int64, matchKeywords []string) (*ent.GameTag, error) {
	if tagID <= 0 {
		return nil, fmt.Errorf("invalid tag ID: %d", tagID)
	}
	gt, err := d.db.GameTag.Query().
		Where(gametag.TagIDEQ(tagID)).
		First(ctx)
	if err == nil && gt != nil {
		// 存在则更新
		updater := d.db.GameTag.
			UpdateOneID(gt.ID)
		if name != "" {
			updater = updater.SetName(name)
		}
		if nameI18N != nil {
			updater = updater.SetNameI18n(nameI18N)
		}
		if len(matchKeywords) > 0 {
			updater = updater.SetMatchKeywords(matchKeywords)
		}
		if status > 0 {
			updater = updater.SetStatus(status)
		}
		if sortNo > 0 {
			updater = updater.SetSortNo(sortNo)
		}
		return updater.Save(ctx)
	}
	// 不存在则创建
	c := d.db.GameTag.
		Create().
		SetTagID(tagID)
	if name != "" {
		c = c.SetName(name)
	}
	if nameI18N != nil {
		c = c.SetNameI18n(nameI18N)
	}
	if len(matchKeywords) > 0 {
		c = c.SetMatchKeywords(matchKeywords)
	}
	if status > 0 {
		c = c.SetStatus(status)
	}
	if sortNo > 0 {
		c = c.SetSortNo(sortNo)
	}
	return c.Save(ctx)
}

// GetActiveGameTagList 获取所有激活状态(status=1)的游戏标签列表
func (d *GameTagDAO) GetActiveGameTagList(ctx context.Context) ([]*ent.GameTag, error) {
	query := d.db.GameTag.Query().
		Where(gametag.StatusEQ(1)).
		Order(ent.Asc(gametag.FieldSortNo))

	items, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query active game tags failed: %w", err)
	}
	return items, nil
}

// GetAllGameTags 获取所有标签列表（按 sort_no 升序）
func (d *GameTagDAO) GetAllGameTags(ctx context.Context) ([]*ent.GameTag, error) {
	return d.db.GameTag.Query().
		Order(ent.Asc(gametag.FieldSortNo)).
		All(ctx)
}

// GetGameTagsBySortNoRange 根据排序号区间获取游戏标签。
func (d *GameTagDAO) GetGameTagsBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameTag, error) {
	tags, err := d.db.GameTag.Query().
		Where(
			gametag.SortNoGTE(minSortNo),
			gametag.SortNoLTE(maxSortNo),
		).
		Order(gametag.BySortNo()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game tags by sort no range failed: %w", err)
	}
	return tags, nil
}

// UpdateGameTagSortNo 更新指定游戏标签的排序号。
func (d *GameTagDAO) UpdateGameTagSortNo(ctx context.Context, id int64, sortNo int64) (*ent.GameTag, error) {
	updated, err := d.db.GameTag.UpdateOneID(id).
		SetSortNo(sortNo).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game tag sort no failed: id=%d, sort_no=%d: %w", id, sortNo, err)
	}
	return updated, nil
}
