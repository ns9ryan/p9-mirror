package dao

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/game"
	"oa.98ent.com/p9/platform-game/rpc/ent/gamecategory"
	"oa.98ent.com/p9/platform-game/rpc/ent/gameprovider"
	"oa.98ent.com/p9/platform-game/rpc/ent/gametag"
	"oa.98ent.com/p9/platform-game/rpc/ent/gametagrelation"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameTagDAO struct {
	db *ent.Client
}

func NewGameTagDAO(db *ent.Client) *GameTagDAO {
	return &GameTagDAO{
		db: db,
	}
}

// GetGameTagByID 根据ID获取游戏标签（包括已删除的）
func (d *GameTagDAO) GetGameTagByID(ctx context.Context, id int64) (*ent.GameTag, error) {
	return d.db.GameTag.Query().
		Where(gametag.IDEQ(id)).
		Only(ctx)
}

// GetGameTagByIDNotDeleted 根据ID获取未删除的游戏标签
func (d *GameTagDAO) GetGameTagByIDNotDeleted(ctx context.Context, id int64) (*ent.GameTag, error) {
	return d.db.GameTag.Query().
		Where(gametag.IDEQ(id)).
		Where(gametag.DeletedAtIsNil()).
		Only(ctx)
}

func (d *GameTagDAO) GetGameTagByName(ctx context.Context, name string) (*ent.GameTag, error) {
	r, err := d.db.GameTag.Query().
		Where(gametag.NameEQ(name)).
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	return r, nil
}

// GetGameTagList 获取游戏标签列表
func (d *GameTagDAO) GetGameTagList(ctx context.Context, tagName string, status int32, isDeleted int32, offset, limit int64) ([]*ent.GameTag, int64, error) {
	query := d.db.GameTag.Query()

	// 处理软删除条件（isDeleted: 0=未删除, 1=已删除, 其他=不过滤）
	if isDeleted == 0 {
		query = query.Where(gametag.DeletedAtIsNil())
	} else if isDeleted == 1 {
		query = query.Where(gametag.DeletedAtNotNil())
	}

	if status > 0 {
		query = query.Where(gametag.StatusEQ(int64(status)))
	}

	if tagName != "" {
		query = query.Where(gametag.NameContains(tagName))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	tags, err := query.
		Order(
			gametag.BySortNo(),
			gametag.ByID(),
		).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return tags, int64(total), nil
}

// CreateGameTag 创建游戏标签并处理勾选列表（自动生成 sort_no = id+10000）
func (d *GameTagDAO) CreateGameTag(ctx context.Context, name string, nameI18n string, matchKeywords []string, status int64, checkItems []*platform_game.TagGameCheckItem) (*ent.GameTag, error) {
	tx, err := d.db.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("开始创建游戏标签事务失败: %w", err)
	}
	defer func() {
		if v := recover(); v != nil {
			_ = tx.Rollback()
			panic(v)
		}
	}()

	// 先创建标签，使用临时 sort_no = 0
	createOp := tx.GameTag.Create().
		SetName(name).
		SetSortNo(0).
		SetStatus(status)

	// 仅当 match_keywords 不为空时才设置，否则使用 schema 中的默认值 []
	if len(matchKeywords) > 0 {
		createOp = createOp.SetMatchKeywords(matchKeywords)
	}

	// 设置多语言字段（如果提供了）
	if nameI18n != "" {
		var i18nMap map[string]string
		if err := json.Unmarshal([]byte(nameI18n), &i18nMap); err == nil {
			createOp = createOp.SetNameI18n(i18nMap)
		}
	}
	// UserFieldsMixin 的 Hooks 会自动设置 user_code 和 user_name
	tag, err := createOp.Save(ctx)
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return nil, fmt.Errorf("%w: 回滚事务失败: %v", err, rerr)
		}
		return nil, fmt.Errorf("创建游戏标签失败: %w", err)
	}

	// 创建后，自动设置 sort_no = id + 10000
	tag, err = tx.GameTag.UpdateOneID(tag.ID).
		SetSortNo(tag.ID + 10000).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return nil, fmt.Errorf("%w: 回滚事务失败: %v", err, rerr)
		}
		return nil, fmt.Errorf("设置游戏标签排序号失败: %w", err)
	}

	if err := d.replaceTagRelationsTx(ctx, tx, tag.ID, checkItems); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return nil, fmt.Errorf("%w: 回滚事务失败: %v", err, rerr)
		}
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交创建游戏标签事务失败: %w", err)
	}
	return tag, nil
}

// UpdateGameTagWithCheckList 更新游戏标签并处理勾选列表（管理事务）
func (d *GameTagDAO) UpdateGameTag(ctx context.Context, id int64, name string, nameI18n string, matchKeywords []string, sortNo int64, status int64, checkItems []*platform_game.TagGameCheckItem) (*ent.GameTag, error) {
	tx, err := d.db.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("开始更新游戏标签事务失败: %w", err)
	}
	defer func() {
		if v := recover(); v != nil {
			_ = tx.Rollback()
			panic(v)
		}
	}()

	updateOne := tx.GameTag.UpdateOneID(id).SetUpdatedAt(time.Now())

	if name != "" {
		updateOne = updateOne.SetName(name)
	}
	if nameI18n != "" {
		var i18nMap map[string]string
		if err := json.Unmarshal([]byte(nameI18n), &i18nMap); err == nil {
			updateOne = updateOne.SetNameI18n(i18nMap)
		}
	}
	if matchKeywords != nil && len(matchKeywords) > 0 {
		updateOne = updateOne.SetMatchKeywords(matchKeywords)
	}
	if sortNo > 0 {
		updateOne = updateOne.SetSortNo(sortNo)
	}
	if status > 0 {
		updateOne = updateOne.SetStatus(status)
	}

	// UserFieldsMixin 的 Hooks 会自动设置 user_code 和 user_name
	tag, err := updateOne.Save(ctx)
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return nil, fmt.Errorf("%w: 回滚事务失败: %v", err, rerr)
		}
		return nil, fmt.Errorf("更新游戏标签失败: %w", err)
	}
	if err := d.replaceTagRelationsTx(ctx, tx, tag.ID, checkItems); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			return nil, fmt.Errorf("%w: 回滚事务失败: %v", err, rerr)
		}
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交更新游戏标签事务失败: %w", err)
	}
	return tag, nil
}

// SoftDeleteGameTag 软删除游戏标签
func (d *GameTagDAO) SoftDeleteGameTag(ctx context.Context, id int64) (*ent.GameTag, error) {
	return d.db.GameTag.UpdateOneID(id).
		SetDeletedAt(time.Now()).
		SetUpdatedAt(time.Now()).
		Save(ctx)
}

func (d *GameTagDAO) GetGameRelations(ctx context.Context, tagID int64) ([]*ent.GameTagRelation, error) {
	// 查询所有标签的关联关系
	relations, err := d.db.GameTagRelation.Query().
		Where(gametagrelation.TagIDEQ(tagID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game_tag_relation failed: %w", err)
	}

	return relations, nil
}

// 根据tagIDs查询 GameTagRelation 表中游戏数量
func (d *GameTagDAO) CountGamesByTagIDs(ctx context.Context, tagIDs []int64) (map[int64]int, error) {
	result := make(map[int64]int)
	for _, tagID := range tagIDs {
		count, err := d.db.GameTagRelation.Query().
			Where(gametagrelation.TagID(tagID)).
			Count(ctx)
		if err != nil {
			return nil, fmt.Errorf("count game_tag_relation failed for tagID %d: %w", tagID, err)
		}
		result[tagID] = count
	}
	return result, nil
}

// GetGameCheckList 获取标签的游戏勾选列表（分页）
// 返回所有游戏及其勾选状态（1=勾选，2=未勾选）
func (d *GameTagDAO) GetGameCheckList(ctx context.Context, tagID int64, checkStatus int32, categoryCode, providerCode string, offset, limit int64) ([]*platform_game.TagGameCheckItemWithName, int64, error) {
	gameQuery := d.db.Game.Query().
		Where(game.DeletedAtIsNil()).
		Where(game.StatusEQ(1))
	if categoryCode != "" {
		gameQuery = gameQuery.Where(game.CategoryCodeEQ(categoryCode))
	}
	if providerCode != "" {
		gameQuery = gameQuery.Where(game.ProviderCodeEQ(providerCode))
	}

	// 获取总数（不带分页）
	total, err := gameQuery.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count games failed: %w", err)
	}

	// 获取分页数据
	games, err := gameQuery.
		Order(game.BySortNo(), game.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query games failed: %w", err)
	}
	if len(games) == 0 {
		return []*platform_game.TagGameCheckItemWithName{}, int64(total), nil
	}

	// 获取当前分页游戏的游戏代码
	gameCodes := make([]string, 0, len(games))
	for _, g := range games {
		gameCodes = append(gameCodes, g.GameCode)
	}

	// 查询这些游戏是否在标签关联中
	tagRelations, err := d.db.GameTagRelation.Query().
		Where(gametagrelation.TagIDEQ(tagID)).
		Where(gametagrelation.GameCodeIn(gameCodes...)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query game_tag_relation failed: %w", err)
	}

	// 构建游戏代码到关联的映射
	relatedCodes := make(map[string]struct{})
	for _, tr := range tagRelations {
		relatedCodes[tr.GameCode] = struct{}{}
	}

	// 构建游戏勾选列表
	gameCheckList := make([]*platform_game.TagGameCheckItemWithName, 0, len(games))
	for _, g := range games {
		status := int32(2) // 默认未勾选
		if _, exists := relatedCodes[g.GameCode]; exists {
			status = 1 // 已勾选
		}

		// 根据 checkStatus 过滤（0=不过滤，1=仅勾选，2=仅未勾选）
		if checkStatus > 0 && checkStatus != status {
			continue
		}

		gameCheckList = append(gameCheckList, &platform_game.TagGameCheckItemWithName{
			Code:        g.GameCode,
			Name:        g.Name,
			CheckStatus: status,
		})
	}

	return gameCheckList, int64(total), nil
}

// replaceTagRelationsTx 在当前事务中替换标签的全部游戏关联关系。
func (d *GameTagDAO) replaceTagRelationsTx(ctx context.Context, tx *ent.Tx, tagID int64, tagGameCheckItems []*platform_game.TagGameCheckItem) error {
	if _, err := tx.GameTagRelation.Delete().
		Where(gametagrelation.TagIDEQ(tagID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("删除游戏标签关联关系失败: %w", err)
	}

	if len(tagGameCheckItems) == 0 {
		return nil
	}

	createBulk := make([]*ent.GameTagRelationCreate, 0)
	seen := make(map[string]struct{})
	for _, rel := range tagGameCheckItems {
		categoryCode := rel.GetCategoryCode()
		providerCode := rel.GetProviderCode()
		gameCode := rel.GetCode()
		key := fmt.Sprintf("%d\x00%s\x00%s\x00%s", tagID, categoryCode, providerCode, gameCode)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if rel.CheckStatus != 1 {
			continue
		}
		// 从数据库校验 categoryCode 是否存在
		if categoryCode != "" {
			exists, err := d.db.GameCategory.Query().
				Where(gamecategory.CategoryCodeEQ(categoryCode)).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf("game category query failed: %s, %w", categoryCode, err)
			}
			if !exists {
				return fmt.Errorf("game category not found: %s", categoryCode)
			}
		}
		// 从数据库校验 providerCode 是否存在
		if providerCode != "" {
			exists, err := d.db.GameProvider.Query().
				Where(gameprovider.ProviderCodeEQ(providerCode)).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf("game provider query failed: %s, %w", providerCode, err)
			}
			if !exists {
				return fmt.Errorf("game provider not found: %s", providerCode)
			}
		}
		// 从数据库校验 gameCode 是否存在
		if gameCode != "" {
			exists, err := d.db.Game.Query().
				Where(game.GameCodeEQ(gameCode)).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf("game query failed: %s, %w", gameCode, err)
			}
			if !exists {
				return fmt.Errorf("game not found: %s", gameCode)
			}
		}

		createBulk = append(createBulk, tx.GameTagRelation.Create().
			SetTagID(tagID).
			SetCategoryCode(categoryCode).
			SetProviderCode(providerCode).
			SetGameCode(gameCode))
	}

	if len(createBulk) == 0 {
		return nil
	}
	if err := tx.GameTagRelation.CreateBulk(createBulk...).Exec(ctx); err != nil {
		return fmt.Errorf("create game tag relation failed: %w", err)
	}
	return nil
}

// GetTagNamesByGameCode 获取游戏的标签列表（包含ID和名称）
func (d *GameTagDAO) GetTagNamesByGameCode(ctx context.Context, gameCode string) ([]*platform_game.GameTag, error) {
	// 查询关联关系，获取该游戏关联的所有标签ID
	relations, err := d.db.GameTagRelation.Query().
		Where(gametagrelation.GameCodeEQ(gameCode)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game_tag_relation failed: %w", err)
	}

	if len(relations) == 0 {
		return []*platform_game.GameTag{}, nil
	}

	// 提取标签ID
	tagIDs := make([]int64, 0, len(relations))
	for _, rel := range relations {
		tagIDs = append(tagIDs, rel.TagID)
	}

	// 查询这些标签的信息
	tags, err := d.db.GameTag.Query().
		Where(gametag.IDIn(tagIDs...)).
		Where(gametag.DeletedAtIsNil()). // 只获取未删除的标签
		Order(gametag.BySortNo(), gametag.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game_tag failed: %w", err)
	}

	// 转换为 proto 结构
	tagProtos := make([]*platform_game.GameTag, 0, len(tags))
	for _, tag := range tags {
		if tag.Name != "" {
			tagProtos = append(tagProtos, &platform_game.GameTag{
				Id:       tag.ID,
				Name:     tag.Name,
				NameI18N: tag.NameI18n,
			})
		}
	}

	return tagProtos, nil
}

// 获取所有标签列表
func (d *GameTagDAO) GetAllGameTagList(ctx context.Context) ([]*ent.GameTag, error) {
	tags, err := d.db.GameTag.Query().
		Where(gametag.DeletedAtIsNil()).
		Order(gametag.BySortNo(), gametag.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	return tags, nil
}

// GetGameTagByMinSortNo 获取sort_no最小的标签
func (d *GameTagDAO) GetGameTagByMinSortNo(ctx context.Context) (*ent.GameTag, error) {
	return d.db.GameTag.Query().
		Where(gametag.DeletedAtIsNil()).
		Order(ent.Asc(gametag.FieldSortNo)).
		First(ctx)
}

func (d *GameTagDAO) GetGameTagBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameTag, error) {
	return d.db.GameTag.Query().
		Where(
			gametag.SortNoGTE(minSortNo),
			gametag.SortNoLTE(maxSortNo),
			gametag.DeletedAtIsNil(),
		).
		Order(gametag.BySortNo()).
		All(ctx)
}

func (d *GameTagDAO) UpdateGameTagSortNo(ctx context.Context, tagID int64, newSortNo int64) error {
	_, err := d.db.GameTag.UpdateOneID(tagID).
		SetSortNo(newSortNo).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update sort no failed: %w", err)
	}
	return nil
}
