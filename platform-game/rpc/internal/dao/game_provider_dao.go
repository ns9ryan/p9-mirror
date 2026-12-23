package dao

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/gameprovider"
)

type GameProviderDAO struct {
	db *ent.Client
}

func NewGameProviderDAO(db *ent.Client) *GameProviderDAO {
	return &GameProviderDAO{
		db: db,
	}
}

// GetGameProviderByID 根据ID获取游戏提供商
func (d *GameProviderDAO) GetGameProviderByID(ctx context.Context, id int64) (*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Where(gameprovider.IDEQ(id)).
		Where(gameprovider.DeletedAtIsNil()).
		Only(ctx)
}

func (d *GameProviderDAO) GetGameProviderByCode(ctx context.Context, providerCode string) (*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeEQ(providerCode)).
		Where(gameprovider.DeletedAtIsNil()).
		Only(ctx)
}

// GetGameProvidersByCodes 批量根据 provider_code 获取供应商（仅未删除）
func (d *GameProviderDAO) GetGameProvidersByCodes(ctx context.Context, providerCodes []string) ([]*ent.GameProvider, error) {
	if len(providerCodes) == 0 {
		return []*ent.GameProvider{}, nil
	}

	providers, err := d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeIn(providerCodes...)).
		Where(gameprovider.DeletedAtIsNil()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query providers by codes failed: %w", err)
	}

	return providers, nil
}

// GetGameProviderList 获取游戏提供商列表
func (d *GameProviderDAO) GetGameProviderList(ctx context.Context, isDeleted int32, status int32, providerCode string, channelCode string, name string, abbreviation string, allowedCountryCode string, blockedCountryCode string, offset, limit int64) ([]*ent.GameProvider, int, error) {
	query := d.db.GameProvider.Query()

	// 处理软删除条件
	if isDeleted == 0 {
		query = query.Where(gameprovider.DeletedAtIsNil())
	} else if isDeleted == 1 {
		query = query.Where(gameprovider.DeletedAtNotNil())
	}

	if status > 0 {
		query = query.Where(gameprovider.StatusEQ(int64(status)))
	}

	if providerCode != "" {
		query = query.Where(gameprovider.ProviderCodeContains(providerCode))
	}

	if channelCode != "" {
		query = query.Where(gameprovider.ChannelCodeEQ(channelCode))
	}

	if name != "" {
		query = query.Where(gameprovider.NameContains(name))
	}
	if abbreviation != "" {
		query = query.Where(gameprovider.AbbreviationContains(abbreviation))
	}

	// 允许国家过滤
	if allowedCountryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("settings->'allowed_countries' ? ")
				b.Arg(allowedCountryCode)
			}))
		})
	}

	// 禁止国家过滤
	if blockedCountryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("settings->'blocked_countries' ? ")
				b.Arg(blockedCountryCode)
			}))
		})
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	providers, err := query.
		Order(
			gameprovider.BySortNo(),
			gameprovider.ByID(),
		).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return providers, total, nil
}

// UpdateGameProvider 更新游戏提供商
func (d *GameProviderDAO) UpdateGameProvider(ctx context.Context, id int64, updates map[string]interface{}) (*ent.GameProvider, error) {
	update := d.db.GameProvider.UpdateOneID(id)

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
		case "logo_url":
			if val, ok := value.(string); ok {
				update = update.SetLogoURL(val)
			}
		case "channel_code":
			if val, ok := value.(string); ok {
				update = update.SetChannelCode(val)
			}
		}
	}

	return update.Save(ctx)
}

func (d *GameProviderDAO) BatchCreateGameProvider(ctx context.Context, items []*ent.GameProviderCreate) ([]*ent.GameProvider, error) {
	if len(items) == 0 {
		return []*ent.GameProvider{}, nil
	}

	records, err := d.db.GameProvider.CreateBulk(items...).Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("batch create failed: %w", err)
	}
	return records, nil
}
func (d *GameProviderDAO) GetGameProviderCount(ctx context.Context) (int, error) {
	count, err := d.db.GameProvider.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count failed: %w", err)
	}
	return count, nil
}

func (d *GameProviderDAO) GetAllGameProviders(ctx context.Context) ([]*ent.GameProvider, error) {
	providers, err := d.db.GameProvider.Query().
		Where(gameprovider.DeletedAtIsNil()).
		Order(
			gameprovider.BySortNo(),
			gameprovider.ByID(),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	return providers, nil
}

func (d *GameProviderDAO) ExistByCode(ctx context.Context, providerCode string) (bool, error) {
	exists, err := d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeEQ(providerCode)).
		Where(gameprovider.DeletedAtIsNil()).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("exist check failed: %w", err)
	}
	return exists, nil
}

// GetPublishedGameProviderList 获取已发布的游戏供应商列表（供分站同步）
func (d *GameProviderDAO) GetPublishedGameProviderList(ctx context.Context, providerCodes []string, offset, limit int64) ([]*ent.GameProvider, int, error) {
	if len(providerCodes) == 0 {
		return []*ent.GameProvider{}, 0, nil
	}

	query := d.db.GameProvider.Query().
		Where(gameprovider.ProviderCodeIn(providerCodes...)).
		Where(gameprovider.DeletedAtIsNil()).
		Where(gameprovider.StatusEQ(1))

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	providers, err := query.
		Order(gameprovider.BySortNo(), gameprovider.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return providers, total, nil
}

// GetGameProviderCodeList 获取游戏供应商code列表（用于前端筛选）
func (d *GameProviderDAO) GetGameProviderCodeList(ctx context.Context) ([]string, error) {
	providers, err := d.db.GameProvider.Query().
		Where(gameprovider.DeletedAtIsNil()).
		Order(gameprovider.BySortNo(), gameprovider.ByID()).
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

// GetGameProviderByMinSortNo 获取sort_no最小的供应商
func (d *GameProviderDAO) GetGameProviderByMinSortNo(ctx context.Context) (*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Where(gameprovider.DeletedAtIsNil()).
		Order(ent.Asc(gameprovider.FieldSortNo)).
		First(ctx)
}

func (d *GameProviderDAO) GetGameProvidersBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameProvider, error) {
	return d.db.GameProvider.Query().
		Where(
			gameprovider.SortNoGTE(minSortNo),
			gameprovider.SortNoLTE(maxSortNo),
			gameprovider.DeletedAtIsNil(),
		).
		Order(gameprovider.BySortNo()).
		All(ctx)
}

func (d *GameProviderDAO) UpdateGameProviderSortNo(ctx context.Context, providerID int64, newSortNo int64) error {
	_, err := d.db.GameProvider.UpdateOneID(providerID).
		SetSortNo(newSortNo).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update sort no failed: %w", err)
	}
	return nil
}
