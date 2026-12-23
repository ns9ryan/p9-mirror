package dao

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/gamehomepagelayout"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameHomepageLayoutDAO struct {
	db *ent.Client
}

func NewGameHomepageLayoutDAO(db *ent.Client) *GameHomepageLayoutDAO {
	return &GameHomepageLayoutDAO{db: db}
}

// GetGameHomepageLayoutByID 根据ID获取首页版面
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutByID(ctx context.Context, id int64) (*ent.GameHomepageLayout, error) {
	return d.db.GameHomepageLayout.Get(ctx, id)
}

// GetGameHomepageLayoutByCode 根据Code获取首页版面
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutByCode(ctx context.Context, code string) (*ent.GameHomepageLayout, error) {
	return d.db.GameHomepageLayout.Query().Where(gamehomepagelayout.CodeEQ(code)).Only(ctx)
}

// GetGameHomepageLayoutList 获取首页版面列表
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutList(ctx context.Context, in *operator_game.GetGameHomepageLayoutListRequest) ([]*ent.GameHomepageLayout, int, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize
	query := d.db.GameHomepageLayout.Query()

	// 应用过滤条件
	if in.Code != "" {
		query = query.Where(gamehomepagelayout.CodeEQ(in.Code))
	}
	if in.Status > 0 {
		query = query.Where(gamehomepagelayout.StatusEQ(int64(in.Status)))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	result, err := query.
		Offset(int(offset)).
		Limit(int(pageSize)).
		Order(ent.Asc(gamehomepagelayout.FieldID)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}
	return result, total, nil
}

// UpdateGameHomepageLayout 更新首页版面
func (d *GameHomepageLayoutDAO) UpdateGameHomepageLayout(ctx context.Context, id int64, status int64, sections []*operator_game.Section) (*ent.GameHomepageLayout, error) {
	updater := d.db.GameHomepageLayout.UpdateOneID(id)

	if status > 0 {
		updater = updater.SetStatus(status)
	}
	if len(sections) > 0 {
		updater = updater.SetSections(sections)
	}

	ghl, err := updater.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game homepage layout failed: %w", err)
	}
	return ghl, nil
}

func (d *GameHomepageLayoutDAO) GetOrUpdateGameHomepageLayout(ctx context.Context, code string, status int64, sections []*operator_game.Section) error {
	ghl, err := d.GetGameHomepageLayoutByCode(ctx, code)
	if err != nil && !ent.IsNotFound(err) {
		return fmt.Errorf("get game homepage layout failed: %w", err)
	}
	if ghl == nil {
		logx.Infof("首页版面 %s 不存在，创建新的", code)
		for _, section := range sections {
			section.InheritPlatform = true
		}
		ghl, err = d.db.GameHomepageLayout.Create().
			SetCode(code).
			SetStatus(status).
			SetSections(sections).
			Save(ctx)
		if err != nil {
			logx.Errorf("创建首页版面失败: code=%s, err=%v", code, err)
			return fmt.Errorf("create game homepage layout failed: %w", err)
		}
		logx.Infof("首页版面创建成功: code=%s, id=%d, operator_code=%s", code, ghl.ID, ghl.OperatorCode)
		return nil
	}
	logx.Infof("首页版面 %s (ID %d, operator_code=%s), 已存在，准备合并", code, ghl.ID, ghl.OperatorCode)
	return d.MergeHomepageLayout(ctx, code, status, ghl.Sections, sections)
}

// 在更新首页版面时，逐个对比 section 的字段，已存在的字段不做更改，只新增不存在的字段
func (d *GameHomepageLayoutDAO) MergeHomepageLayout(ctx context.Context, code string, status int64, oldSections, newSections []*operator_game.Section) error {
	updater := d.db.GameHomepageLayout.Update().Where(gamehomepagelayout.CodeEQ(code))

	if status > 0 {
		updater = updater.SetStatus(status)
		logx.Infof("[首页版面合并] code=%s, 更新 status=%d", code, status)
	}
	if len(newSections) > 0 {
		logx.Infof("[首页版面合并] code=%s, 合并 section, 新增数=%d", code, len(newSections))
		for _, newSection := range newSections {
			// 判断是否有新增的 section
			isExist := false
			// 逐个对比 section 的字段，已存在的字段不做更改，只新增不存在的字段
			for _, oldSection := range oldSections {
				if oldSection.SectionCode == newSection.SectionCode {
					oldSection.InheritPlatform = true
					isExist = true
					if oldSection.Config == nil {
						oldSection.Config = newSection.Config
						logx.Infof("[首页版面合并] code=%s, 新增 section config=%s", code, newSection.SectionCode)
					}
					if oldSection.Logo == "" {
						oldSection.Logo = newSection.Logo
						logx.Infof("[首页版面合并] code=%s, 新增 section logo=%s", code, newSection.SectionCode)
					}
					if oldSection.Games == nil {
						oldSection.Games = newSection.Games
						logx.Infof("[首页版面合并] code=%s, 新增 section games=%s", code, newSection.SectionCode)
					} else {
						// 合并已有的 games，避免重复
						existingGames := make(map[string]bool)
						for _, g := range oldSection.Games {
							existingGames[g.GameCode] = true
						}
						for _, g := range newSection.Games {
							if !existingGames[g.GameCode] {
								oldSection.Games = append(oldSection.Games, g)
								logx.Infof("[首页版面合并] code=%s, 新增 section game=%s", code, g.GameCode)
							}
						}
					}
					if oldSection.Activities == nil {
						oldSection.Activities = newSection.Activities
						logx.Infof("[首页版面合并] code=%s, 新增 section activities=%s", code, newSection.SectionCode)
					} else {
						// 合并已有的 activities，避免重复
						existingActivities := make(map[string]bool)
						for _, a := range oldSection.Activities {
							existingActivities[a.ActivityId] = true
						}
						for _, a := range newSection.Activities {
							if !existingActivities[a.ActivityId] {
								oldSection.Activities = append(oldSection.Activities, a)
								logx.Infof("[首页版面合并] code=%s, 新增 section activity=%s", code, a.ActivityId)
							}
						}
					}
					break
				}
			}
			if !isExist {
				oldSections = append(oldSections, newSection)
				logx.Infof("[首页版面合并] code=%s, 新增 section=%s", code, newSection.SectionCode)
			}
		}
		updater = updater.SetSections(oldSections)
	}

	_, err := updater.Save(ctx)
	if err != nil {
		logx.Errorf("[首页版面合并] 合并失败: code=%s, err=%v", code, err)
		return fmt.Errorf("update game homepage layout failed: %w", err)
	}

	logx.Infof("[首页版面合并] 合并成功: code=%s", code)
	return nil
}

// GetAllHomepageLayoutList 获取首页版面列表
func (d *GameHomepageLayoutDAO) GetAllHomepageLayoutList(ctx context.Context) ([]*ent.GameHomepageLayout, error) {
	query := d.db.GameHomepageLayout.Query()

	items, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("get homepage layout list failed: %w", err)
	}
	return items, nil
}

func (d *GameHomepageLayoutDAO) DeleteGameNotIn(ctx context.Context, publishedCodeSet map[string]bool) (int, error) {
	// 查询该分站的所有首页版面
	homepageLayoutList, err := d.GetAllHomepageLayoutList(ctx)
	if err != nil {
		return 0, fmt.Errorf("query homepage layouts failed: %w", err)
	}

	// 找出需要删除的首页版面
	var idsToDelete []int64
	for _, g := range homepageLayoutList {
		if !publishedCodeSet[g.Code] {
			idsToDelete = append(idsToDelete, g.ID)
		}
	}

	// 删除
	if len(idsToDelete) == 0 {
		return 0, nil
	}

	count, err := d.db.GameHomepageLayout.Delete().
		Where(gamehomepagelayout.IDIn(idsToDelete...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete homepage layouts failed: %w", err)
	}

	return count, nil
}

// GetActiveGameHomepageLayoutCodes 获取所有激活状态(status=1)的首页版面code列表
func (d *GameHomepageLayoutDAO) GetActiveGameHomepageLayoutCodes(ctx context.Context) ([]string, error) {
	query := d.db.GameHomepageLayout.Query().
		Where(gamehomepagelayout.StatusEQ(1)).
		Order(ent.Asc(gamehomepagelayout.FieldID))

	items, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query active homepage layouts failed: %w", err)
	}

	var codes []string
	for _, item := range items {
		codes = append(codes, item.Code)
	}
	return codes, nil
}
