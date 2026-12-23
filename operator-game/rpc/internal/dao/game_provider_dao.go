package dao

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/gameprovider"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameProviderDAO struct {
	db *ent.Client
}

func NewGameProviderDAO(db *ent.Client) *GameProviderDAO {
	return &GameProviderDAO{db: db}
}

// GetGameProviderByID 根据ID获取游戏供应商
func (d *GameProviderDAO) GetGameProviderByID(ctx context.Context, id int64) (*ent.GameProvider, error) {
	return d.db.GameProvider.Get(ctx, id)
}

// GetGameProviderByCode 根据Code获取游戏供应商
func (d *GameProviderDAO) GetGameProviderByCode(ctx context.Context, providerCode string) (*ent.GameProvider, error) {
	provider, err := d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeEQ(providerCode)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return provider, nil
}

// GetGameProviderList 获取游戏供应商列表
func (d *GameProviderDAO) GetGameProviderList(ctx context.Context, in *operator_game.GetGameProviderListRequest) ([]*ent.GameProvider, int, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize
	query := d.db.GameProvider.Query()

	// 应用过滤条件
	if in.ProviderCode != "" {
		query = query.Where(gameprovider.ProviderCodeEQ(in.ProviderCode))
	}
	if in.ChannelCode != "" {
		query = query.Where(gameprovider.ChannelCodeEQ(in.ChannelCode))
	}
	if in.Name != "" {
		query = query.Where(gameprovider.NameContains(in.Name))
	}
	if in.Abbreviation != "" {
		query = query.Where(gameprovider.AbbreviationContains(in.Abbreviation))
	}
	// 允许国家过滤
	if in.AllowedCountryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("settings->'allowed_countries' ? ")
				b.Arg(in.AllowedCountryCode)
			}))
		})
	}

	// 禁止国家过滤
	if in.BlockedCountryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("settings->'blocked_countries' ? ")
				b.Arg(in.BlockedCountryCode)
			}))
		})
	}
	if in.Status > 0 {
		query = query.Where(gameprovider.StatusEQ(int64(in.Status)))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 分页
	result, err := query.
		Offset(int(offset)).
		Limit(int(pageSize)).
		Order(ent.Asc(gameprovider.FieldSortNo)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}
	return result, total, nil
}

// GetAllGameProviderList 获取所有游戏供应商列表
func (d *GameProviderDAO) GetAllGameProviderList(ctx context.Context) ([]*ent.GameProvider, error) {
	return d.db.GameProvider.Query().All(ctx)
}

// UpdateGameProvider 更新游戏供应商
func (d *GameProviderDAO) UpdateGameProvider(ctx context.Context, id int64, sortNo, status int64) (*ent.GameProvider, error) {
	updater := d.db.GameProvider.UpdateOneID(id)

	if sortNo > 0 {
		updater = updater.SetSortNo(sortNo)
	}
	if status > 0 {
		updater = updater.SetStatus(status)
	}

	gp, err := updater.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game provider failed: %w", err)
	}
	return gp, nil
}

// CreateGameProvider 创建游戏供应商
func (d *GameProviderDAO) CreateGameProvider(ctx context.Context, providerCode string, channelCode string, name string, logoURL *string, sortNo, status int64, abbreviation string, settings *operator_game.GameProviderSettings) (*ent.GameProvider, error) {
	creator := d.db.GameProvider.Create().
		SetProviderCode(providerCode).
		SetChannelCode(channelCode).
		SetName(name).
		SetSortNo(sortNo).
		SetStatus(status)
	if settings != nil {
		creator = creator.SetSettings(settings)
	}
	if abbreviation != "" {
		creator = creator.SetAbbreviation(abbreviation)
	}
	if logoURL != nil && *logoURL != "" {
		creator = creator.SetLogoURL(*logoURL)
	}

	gp, err := creator.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("create game provider failed: %w", err)
	}
	return gp, nil
}

// GetOrUpdateGameProvider 获取或更新游戏供应商（更新除了sortNo和status之外的所有字段）
func (d *GameProviderDAO) GetOrUpdateGameProvider(ctx context.Context, providerCode string, channelCode string, name string, logoURL *string, sortNo, status int64, abbreviation string, settings *operator_game.GameProviderSettings) (*ent.GameProvider, error) {
	// 先查询是否存在
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	logx.Debugf("[供应商查询] 查询条件: provider_code=%s, operator_code=%s", providerCode, opCode)
	gp, err := d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeEQ(providerCode)).
		First(ctx)
	if err == nil && gp != nil {
		logx.Infof("游戏供应商 %s (ID %d, operator_code=%s), 已存在，准备更新", providerCode, gp.ID, gp.OperatorCode)
		// 存在则更新其他字段（除了sortNo和status）
		updater := d.db.GameProvider.UpdateOneID(gp.ID).SetChannelCode(channelCode)
		if name != "" {
			updater = updater.SetName(name)
		}
		if logoURL != nil && *logoURL != "" {
			updater = updater.SetLogoURL(*logoURL)
		}
		if abbreviation != "" {
			updater = updater.SetAbbreviation(abbreviation)
		}
		if settings != nil {
			updater = updater.SetSettings(settings)
		}
		result, err := updater.Save(ctx)
		if err != nil {
			logx.Errorf("游戏供应商更新失败: code=%s, id=%d, operator_code=%s, err=%v", providerCode, gp.ID, gp.OperatorCode, err)
			return nil, fmt.Errorf("update game provider failed: %w", err)
		}
		logx.Infof("游戏供应商更新成功: code=%s, id=%d, operator_code=%s", providerCode, result.ID, result.OperatorCode)
		return result, nil
	}

	logx.Infof("游戏供应商 %s 不存在，创建新的", providerCode)
	// 不存在则创建新的
	return d.CreateGameProvider(ctx, providerCode, channelCode, name, logoURL, sortNo, status, abbreviation, settings)
}

// DeleteGameProviderNotIn 删除不在给定编码集合中的游戏供应商
func (d *GameProviderDAO) DeleteGameProviderNotIn(ctx context.Context, providerCodeSet map[string]bool) (int, error) {
	// 查询该分站的所有供应商
	providers, err := d.db.GameProvider.Query().
		Select(gameprovider.FieldID, gameprovider.FieldProviderCode).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query game providers failed: %w", err)
	}

	// 找出需要删除的供应商
	var idsToDelete []int64
	for _, prov := range providers {
		if !providerCodeSet[prov.ProviderCode] {
			idsToDelete = append(idsToDelete, prov.ID)
		}
	}

	// 删除
	if len(idsToDelete) == 0 {
		return 0, nil
	}

	count, err := d.db.GameProvider.Delete().
		Where(gameprovider.IDIn(idsToDelete...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete game providers failed: %w", err)
	}

	return count, nil
}

// GetGameProviderCodeList 获取所有游戏厂商code列表（用于前端筛选）
func (d *GameProviderDAO) GetGameProviderCodeList(ctx context.Context) ([]string, error) {
	providers, err := d.db.GameProvider.Query().
		Order(ent.Asc(gameprovider.FieldSortNo), ent.Asc(gameprovider.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	var codes []string
	for _, provider := range providers {
		codes = append(codes, provider.ProviderCode)
	}
	return codes, nil
}

// CountGameProviderByChannel 统计指定渠道的游戏供应商数量
func (d *GameProviderDAO) CountGameProviderByChannel(ctx context.Context, channelCode string) (int, error) {
	return d.db.GameProvider.Query().
		Where(gameprovider.ChannelCodeEQ(channelCode)).
		Count(ctx)
}

// GetGameProviderByMinSortNo 获取 sort_no 最小的供应商记录
func (d *GameProviderDAO) GetGameProviderByMinSortNo(ctx context.Context) (*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Order(ent.Asc(gameprovider.FieldSortNo)).
		First(ctx)
}

// GetAllGameProviders 获取所有供应商列表（按 sort_no 升序）
func (d *GameProviderDAO) GetAllGameProviders(ctx context.Context) ([]*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Order(ent.Asc(gameprovider.FieldSortNo)).
		All(ctx)
}
// GetGameProvidersBySortNoRange 根据排序号区间获取游戏厂商。
func (d *GameProviderDAO) GetGameProvidersBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameProvider, error) {
	providers, err := d.db.GameProvider.Query().
		Where(
			gameprovider.SortNoGTE(minSortNo),
			gameprovider.SortNoLTE(maxSortNo),
		).
		Order(gameprovider.BySortNo()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game providers by sort no range failed: %w", err)
	}
	return providers, nil
}

// UpdateGameProviderSortNo 更新指定游戏厂商的排序号。
func (d *GameProviderDAO) UpdateGameProviderSortNo(ctx context.Context, id int64, sortNo int64) (*ent.GameProvider, error) {
	updated, err := d.db.GameProvider.UpdateOneID(id).
		SetSortNo(sortNo).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game provider sort no failed: id=%d, sort_no=%d: %w", id, sortNo, err)
	}
	return updated, nil
}
