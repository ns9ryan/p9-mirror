package dao

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/gamecategory"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameCategoryDAO struct {
	db *ent.Client
}

func NewGameCategoryDAO(db *ent.Client) *GameCategoryDAO {
	return &GameCategoryDAO{db: db}
}

// GetGameCategoryByID 根据ID获取游戏分类
func (d *GameCategoryDAO) GetGameCategoryByID(ctx context.Context, id int64) (*ent.GameCategory, error) {
	return d.db.GameCategory.Get(ctx, id)
}

// GetGameCategoryByCode 根据分类编码获取游戏分类
func (d *GameCategoryDAO) GetGameCategoryByCode(ctx context.Context, categoryCode string) (*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeEQ(categoryCode)).
		First(ctx)
}

// GetGameCategoryList 获取游戏分类列表
func (d *GameCategoryDAO) GetGameCategoryList(ctx context.Context, in *operator_game.GetGameCategoryListRequest) ([]*ent.GameCategory, int, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize
	query := d.db.GameCategory.Query()

	// 应用过滤条件
	if in.CategoryCode != "" {
		query = query.Where(gamecategory.CategoryCodeEQ(in.CategoryCode))
	}
	if in.Status > 0 {
		query = query.Where(gamecategory.StatusEQ(int64(in.Status)))
	}
	if in.Name != "" {
		lang := in.Lang
		name := in.Name
		if lang != "" {
			query = query.Where(func(s *sql.Selector) {
				s.Where(
					sql.ExprP(
						"COALESCE(name_i18n->>?, '') ILIKE ?",
						[]interface{}{lang, "%" + name + "%"},
					),
				)
			})
		} else {
			query = query.Where(gamecategory.NameContains(name))
		}
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	result, err := query.
		Offset(int(offset)).
		Limit(int(pageSize)).
		Order(ent.Asc(gamecategory.FieldSortNo)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}
	return result, total, nil
}

// UpdateGameCategory 更新游戏分类
func (d *GameCategoryDAO) UpdateGameCategory(ctx context.Context, id int64, sortNo, status int64) (*ent.GameCategory, error) {
	updater := d.db.GameCategory.UpdateOneID(id)

	if sortNo > 0 {
		updater = updater.SetSortNo(sortNo)
	}
	if status > 0 {
		updater = updater.SetStatus(status)
	}

	gc, err := updater.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game category failed: %w", err)
	}
	return gc, nil
}

// CreateGameCategory 创建游戏分类
func (d *GameCategoryDAO) CreateGameCategory(ctx context.Context, categoryCode string, name string, name_i18n map[string]string, sortNo, status int64) (*ent.GameCategory, error) {
	gc, err := d.db.GameCategory.Create().
		SetCategoryCode(categoryCode).
		SetName(name).
		SetNameI18n(name_i18n).
		SetSortNo(sortNo).
		SetStatus(status).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("create game category failed: %w", err)
	}
	return gc, nil
}

// GetOrUpdateGameCategory 获取或更新游戏分类（存在则保留，不存在则创建）
func (d *GameCategoryDAO) GetOrUpdateGameCategory(ctx context.Context, categoryCode string, name string, name_i18n map[string]string, sortNo, status int64) (*ent.GameCategory, error) {
	// 先查询是否存在
	gc, err := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeEQ(categoryCode)).
		First(ctx)
	if err == nil && gc != nil {
		logx.Infof("游戏分类 %s (ID %d), 已存在，准备更新", categoryCode, gc.ID)
		// 存在则更新其他字段（除了sortNo和status）
		updater := d.db.GameCategory.UpdateOneID(gc.ID)
		if name != "" {
			updater = updater.SetName(name)
		}
		if name_i18n != nil {
			updater = updater.SetNameI18n(name_i18n)
		}
		result, err := updater.Save(ctx)
		if err != nil {
			logx.Errorf("游戏分类更新失败: code=%s, id=%d, err=%v", categoryCode, gc.ID, err)
			return nil, fmt.Errorf("update game category failed: %w", err)
		}
		logx.Infof("游戏分类更新成功: code=%s, id=%d", categoryCode, result.ID)
		return result, nil
	}

	logx.Infof("游戏分类 %s 不存在，创建新的", categoryCode)
	// 不存在则创建新的
	return d.CreateGameCategory(ctx, categoryCode, name, name_i18n, sortNo, status)
}

// DeleteGameCategoryNotIn 删除不在给定编码集合中的游戏分类
func (d *GameCategoryDAO) DeleteGameCategoryNotIn(ctx context.Context, categoryCodeSet map[string]bool) (int, error) {
	// 查询该分站的所有分类
	categories, err := d.db.GameCategory.Query().
		Select(gamecategory.FieldID, gamecategory.FieldCategoryCode).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query game categories failed: %w", err)
	}

	// 找出需要删除的分类
	var idsToDelete []int64
	for _, cat := range categories {
		if !categoryCodeSet[cat.CategoryCode] {
			idsToDelete = append(idsToDelete, cat.ID)
		}
	}

	// 删除
	if len(idsToDelete) == 0 {
		return 0, nil
	}

	count, err := d.db.GameCategory.Delete().
		Where(gamecategory.IDIn(idsToDelete...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete game categories failed: %w", err)
	}

	return count, nil
}

// GetAllGameCategoryList 获取所有游戏分类列表
func (d *GameCategoryDAO) GetAllGameCategoryList(ctx context.Context) ([]*ent.GameCategory, error) {
	return d.db.GameCategory.Query().All(ctx)
}

// GetGameCategoryCodeList 获取所有游戏分类code列表（用于前端筛选）
func (d *GameCategoryDAO) GetGameCategoryCodeList(ctx context.Context) ([]string, error) {
	categories, err := d.db.GameCategory.Query().
		Order(ent.Asc(gamecategory.FieldSortNo), ent.Asc(gamecategory.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	var codes []string
	for _, category := range categories {
		codes = append(codes, category.CategoryCode)
	}
	return codes, nil
}

// GetCategoryCodeInfoList 根据分类编码列表获取分类信息列表
func (d *GameCategoryDAO) GetCategoryCodeInfoList(ctx context.Context, categoryCodes []string) []*operator_game.GameCategoryCodeInfo {
	var result []*operator_game.GameCategoryCodeInfo
	if len(categoryCodes) == 0 {
		return result
	}

	categories, err := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeIn(categoryCodes...)).
		All(ctx)
	if err != nil {
		logx.Errorf("query game categories failed: %v", err)
		return result
	}

	for _, category := range categories {
		result = append(result, &operator_game.GameCategoryCodeInfo{
			Code:     category.CategoryCode,
			Name:     category.Name,
			NameI18N: category.NameI18n,
		})
	}
	return result
}

// GetCategoryCodeInfo 根据分类编码获取分类信息
func (d *GameCategoryDAO) GetCategoryCodeInfo(ctx context.Context, categoryCode string) *operator_game.GameCategoryCodeInfo {
	category, err := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCode(categoryCode)).
		Only(ctx)
	if err != nil {
		logx.Errorf("query game category failed: %v", err)
		return nil
	}
	return &operator_game.GameCategoryCodeInfo{
		Code:     category.CategoryCode,
		Name:     category.Name,
		NameI18N: category.NameI18n,
	}
}

// GetGameCategoryByMinSortNo 获取 sort_no 最小的分类记录
func (d *GameCategoryDAO) GetGameCategoryByMinSortNo(ctx context.Context) (*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Order(ent.Asc(gamecategory.FieldSortNo)).
		First(ctx)
}

// GetAllGameCategories 获取所有分类列表（按 sort_no 升序）
func (d *GameCategoryDAO) GetAllGameCategories(ctx context.Context) ([]*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Order(ent.Asc(gamecategory.FieldSortNo)).
		All(ctx)
}

// GetGameCategoriesBySortNoRange 根据排序号区间获取游戏分类。
func (d *GameCategoryDAO) GetGameCategoriesBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameCategory, error) {
	categories, err := d.db.GameCategory.Query().
		Where(
			gamecategory.SortNoGTE(minSortNo),
			gamecategory.SortNoLTE(maxSortNo),
		).
		Order(gamecategory.BySortNo()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game categories by sort no range failed: %w", err)
	}
	return categories, nil
}

// UpdateGameCategorySortNo 更新指定游戏分类的排序号。
func (d *GameCategoryDAO) UpdateGameCategorySortNo(ctx context.Context, id int64, sortNo int64) (*ent.GameCategory, error) {
	updated, err := d.db.GameCategory.UpdateOneID(id).
		SetSortNo(sortNo).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game category sort no failed: id=%d, sort_no=%d: %w", id, sortNo, err)
	}
	return updated, nil
}
