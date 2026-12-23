package dao

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/gamecategory"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameCategoryDAO struct {
	db *ent.Client
}

func NewGameCategoryDAO(db *ent.Client) *GameCategoryDAO {
	return &GameCategoryDAO{
		db: db,
	}
}

// GetGameCategoryByID 根据ID获取游戏分类
func (d *GameCategoryDAO) GetGameCategoryByID(ctx context.Context, id int64) (*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(gamecategory.IDEQ(id)).
		Where(gamecategory.DeletedAtIsNil()).
		Only(ctx)
}

// GetGameCategoryList 获取游戏分类列表
func (d *GameCategoryDAO) GetGameCategoryList(ctx context.Context, isDeleted int32, status int32, categoryCode string, name string, lang string, offset, limit int64) ([]*ent.GameCategory, int, error) {
	query := d.db.GameCategory.Query()

	// 处理软删除条件
	if isDeleted == 0 {
		query = query.Where(gamecategory.DeletedAtIsNil())
	} else if isDeleted == 1 {
		query = query.Where(gamecategory.DeletedAtNotNil())
	}

	if status > 0 {
		query = query.Where(gamecategory.StatusEQ(int64(status)))
	}

	if categoryCode != "" {
		query = query.Where(gamecategory.CategoryCodeContains(categoryCode))
	}
	if name != "" {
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

	// 获取分页数据
	categories, err := query.
		Order(
			gamecategory.BySortNo(),
			gamecategory.ByID(),
		).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return categories, total, nil
}

func (d *GameCategoryDAO) GetAllGameCategories(ctx context.Context) ([]*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(gamecategory.DeletedAtIsNil()).
		Order(
			gamecategory.BySortNo(),
			gamecategory.ByID(),
		).
		All(ctx)
}

// 更新游戏分类
func (d *GameCategoryDAO) UpdateGameCategory(ctx context.Context, id int64, updates map[string]interface{}) (*ent.GameCategory, error) {
	update := d.db.GameCategory.UpdateOneID(id)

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

func (d *GameCategoryDAO) BatchCreateGameCategory(ctx context.Context, items []*ent.GameCategoryCreate) ([]*ent.GameCategory, error) {
	if len(items) == 0 {
		return []*ent.GameCategory{}, nil
	}

	records, err := d.db.GameCategory.CreateBulk(items...).Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("batch create failed: %w", err)
	}
	return records, nil
}

func (d *GameCategoryDAO) GetGameCategoryByCode(ctx context.Context, categoryCode string) (*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeEQ(categoryCode)).
		Where(gamecategory.DeletedAtIsNil()).
		Only(ctx)
}

func (d *GameCategoryDAO) GetGameCategoryCount(ctx context.Context) (int, error) {
	count, err := d.db.GameCategory.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count failed: %w", err)
	}
	return count, nil
}

func (d *GameCategoryDAO) ExistByCode(ctx context.Context, categoryCode string) (bool, error) {
	exists, err := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeEQ(categoryCode)).
		Where(gamecategory.DeletedAtIsNil()).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("exist check failed: %w", err)
	}
	return exists, nil
}

// GetPublishedGameCategoryList 获取已发布的游戏分类列表（供分站同步）
func (d *GameCategoryDAO) GetPublishedGameCategoryList(ctx context.Context, categoryCodes []string, offset, limit int64) ([]*ent.GameCategory, int, error) {
	if len(categoryCodes) == 0 {
		return []*ent.GameCategory{}, 0, nil
	}

	query := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeIn(categoryCodes...)).
		Where(gamecategory.DeletedAtIsNil()).
		Where(gamecategory.StatusEQ(1))

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	categories, err := query.
		Order(gamecategory.BySortNo(), gamecategory.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return categories, total, nil
}

// GetGameCategoryCodeList 获取游戏分类code列表（用于前端筛选）
func (d *GameCategoryDAO) GetGameCategoryCodeList(ctx context.Context) ([]string, error) {
	categories, err := d.db.GameCategory.Query().
		Where(gamecategory.DeletedAtIsNil()).
		Order(gamecategory.BySortNo(), gamecategory.ByID()).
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

// GetCategoryCodeInfoList 根据分类code列表生成 GameCategoryCodeInfo 列表
func (d *GameCategoryDAO) GetCategoryCodeInfoList(ctx context.Context, categoryCodes []string) []*platform_game.GameCategoryCodeInfo {
	categoryCodeInfoList := make([]*platform_game.GameCategoryCodeInfo, 0, len(categoryCodes))
	query := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCodeIn(categoryCodes...)).
		Where(gamecategory.DeletedAtIsNil()).
		Where(gamecategory.StatusEQ(1))
	categories, err := query.All(ctx)
	if err != nil {
		logx.Errorf("[GetCategoryCodeInfoList] query failed: %v", err)
		return nil
	}
	for _, category := range categories {
		categoryCodeInfoList = append(categoryCodeInfoList, &platform_game.GameCategoryCodeInfo{
			CategoryCode: category.CategoryCode,
			Name:         category.Name,
			NameI18N:     category.NameI18n,
		})
	}
	return categoryCodeInfoList
}

// GetCategoryCodeInfo 根据分类编码获取分类信息
func (d *GameCategoryDAO) GetCategoryCodeInfo(ctx context.Context, categoryCode string) *platform_game.GameCategoryCodeInfo {
	category, err := d.db.GameCategory.Query().
		Where(gamecategory.CategoryCode(categoryCode)).
		Where(gamecategory.DeletedAtIsNil()).
		Only(ctx)
	if err != nil {
		logx.Errorf("[GetCategoryCodeInfo] query failed: %v", err)
		return nil
	}
	return &platform_game.GameCategoryCodeInfo{
		CategoryCode: category.CategoryCode,
		Name:         category.Name,
		NameI18N:     category.NameI18n,
	}
}

// GetGameCategoryByMinSortNo 获取sort_no最小的分类
func (d *GameCategoryDAO) GetGameCategoryByMinSortNo(ctx context.Context) (*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(gamecategory.DeletedAtIsNil()).
		Order(ent.Asc(gamecategory.FieldSortNo)).
		First(ctx)
}

func (d *GameCategoryDAO) GetGameCategoryBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameCategory, error) {
	return d.db.GameCategory.Query().
		Where(
			gamecategory.SortNoGTE(minSortNo),
			gamecategory.SortNoLTE(maxSortNo),
			gamecategory.DeletedAtIsNil(),
		).
		Order(gamecategory.BySortNo()).
		All(ctx)
}

func (d *GameCategoryDAO) UpdateGameCategorySortNo(ctx context.Context, channelID int64, newSortNo int64) error {
	_, err := d.db.GameCategory.UpdateOneID(channelID).
		SetSortNo(newSortNo).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update sort no failed: %w", err)
	}
	return nil
}
