package dao

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/gamehomepagelayout"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameHomepageLayoutDAO struct {
	db *ent.Client
}

func NewGameHomepageLayoutDAO(db *ent.Client) *GameHomepageLayoutDAO {
	return &GameHomepageLayoutDAO{
		db: db,
	}
}

// GetGameHomepageLayoutByID 根据ID获取游戏首页版面
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutByID(ctx context.Context, id int64) (*ent.GameHomepageLayout, error) {
	return d.db.GameHomepageLayout.Query().
		Where(gamehomepagelayout.IDEQ(id)).
		Only(ctx)
}

// GetGameHomepageLayoutByCode 根据Code获取游戏首页版面
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutByCode(ctx context.Context, code string) (*ent.GameHomepageLayout, error) {
	return d.db.GameHomepageLayout.Query().
		Where(gamehomepagelayout.CodeEQ(code)).
		Only(ctx)
}

// GetGameHomepageLayoutList 获取游戏首页版面列表
func (d *GameHomepageLayoutDAO) GetGameHomepageLayoutList(ctx context.Context, code string, status int64, offset, limit int64) ([]*ent.GameHomepageLayout, int, error) {
	query := d.db.GameHomepageLayout.Query()

	if code != "" {
		query = query.Where(gamehomepagelayout.CodeEQ(code))
	}

	if status > 0 {
		query = query.Where(gamehomepagelayout.StatusEQ(status))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	layouts, err := query.
		Order(gamehomepagelayout.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return layouts, total, nil
}

// UpdateGameHomepageLayout 更新游戏首页版面
func (d *GameHomepageLayoutDAO) UpdateGameHomepageLayout(ctx context.Context, id int64, sections []*platform_game.Section, status int64) (*ent.GameHomepageLayout, error) {
	update := d.db.GameHomepageLayout.UpdateOneID(id)

	// sections 必须是 []platform_game.Section 类型
	if sections != nil {
		ss := make([]platform_game.Section, 0, len(sections))
		for _, s := range sections {
			ss = append(ss, *s)
		}
		update = update.SetSections(ss)
	}

	update = update.SetStatus(status)
	// UserFieldsMixin 的 Hooks 会自动设置 user_code 和 user_name
	layout, err := update.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update failed: %w", err)
	}

	return layout, nil
}

// GetAllGameHomepageLayouts 获取所有游戏首页版面
func (d *GameHomepageLayoutDAO) GetAllGameHomepageLayouts(ctx context.Context) ([]*ent.GameHomepageLayout, error) {
	return d.db.GameHomepageLayout.Query().
		All(ctx)
}
