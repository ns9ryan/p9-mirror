package dao

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/game"
	"oa.98ent.com/p9/platform-game/rpc/ent/gamechannel"
	"oa.98ent.com/p9/platform-game/rpc/ent/gameprovider"
)

type GameChannelDAO struct {
	db *ent.Client
}

func NewGameChannelDAO(db *ent.Client) *GameChannelDAO {
	return &GameChannelDAO{
		db: db,
	}
}

// GetGameChannelByID 根据ID获取游戏渠道
func (d *GameChannelDAO) GetGameChannelByID(ctx context.Context, id int64) (*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Where(gamechannel.IDEQ(id)).
		Where(gamechannel.DeletedAtIsNil()).
		Only(ctx)
}

func (d *GameChannelDAO) GetGameChannelByCode(ctx context.Context, sourceChannelCode string) (*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Where(gamechannel.ChannelCodeEQ(sourceChannelCode)).
		Where(gamechannel.DeletedAtIsNil()).
		Only(ctx)
}

// GetGameChannelList 获取游戏渠道列表
func (d *GameChannelDAO) GetGameChannelList(ctx context.Context, isDeleted int32, status int32, channelCode string, categoryCode string, providerCode string, name string, loadType int32, offset, limit int64) ([]*ent.GameChannel, int, error) {
	query := d.db.GameChannel.Query()

	// 处理软删除条件
	if isDeleted == 0 {
		query = query.Where(gamechannel.DeletedAtIsNil())
	} else if isDeleted == 1 {
		query = query.Where(gamechannel.DeletedAtNotNil())
	}

	if status > 0 {
		query = query.Where(gamechannel.StatusEQ(int64(status)))
	}

	if channelCode != "" {
		query = query.Where(gamechannel.ChannelCodeEQ(channelCode))
	} else if providerCode != "" {
		// 查询provider表中对应的channel code
		provider, err := d.db.GameProvider.Query().
			Where(gameprovider.ProviderCodeEQ(providerCode)).
			Where(gameprovider.DeletedAtIsNil()).
			Only(ctx)
		channelCode = ""
		if err == nil && provider != nil {
			channelCode = provider.ChannelCode
			logx.Infof("Found provider with channel code: %s", channelCode)
		} else {
			logx.Infof("Provider not found for provider code: %s", providerCode)
			return []*ent.GameChannel{}, 0, nil
		}
		query = query.Where(gamechannel.ChannelCodeEQ(channelCode))
	}

	if name != "" {
		query = query.Where(gamechannel.NameContains(name))
	}

	if loadType > 0 {
		query = query.Where(gamechannel.LoadTypeEQ(int64(loadType)))
	}

	// 按分类过滤
	if categoryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("category_list ? ")
				b.Arg(categoryCode)
			}))
		})
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	channels, err := query.
		Order(
			gamechannel.BySortNo(),
			gamechannel.ByID(),
		).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return channels, total, nil
}

func (d *GameChannelDAO) GetAllGameChannels(ctx context.Context) ([]*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Where(gamechannel.DeletedAtIsNil()).
		Order(
			gamechannel.BySortNo(),
			gamechannel.ByID(),
		).
		All(ctx)
}

// UpdateGameChannel 更新游戏渠道
func (d *GameChannelDAO) UpdateGameChannel(ctx context.Context, id int64, updates map[string]interface{}) (*ent.GameChannel, error) {
	update := d.db.GameChannel.UpdateOneID(id)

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

func (d *GameChannelDAO) BatchCreateGameChannel(ctx context.Context, items []*ent.GameChannelCreate) ([]*ent.GameChannel, error) {
	if len(items) == 0 {
		return []*ent.GameChannel{}, nil
	}

	records, err := d.db.GameChannel.CreateBulk(items...).Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("batch create failed: %w", err)
	}
	return records, nil
}

func (d *GameChannelDAO) GetGameChannelCount(ctx context.Context) (int, error) {
	count, err := d.db.GameChannel.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count failed: %w", err)
	}
	return count, nil
}

func (d *GameChannelDAO) ExistByCode(ctx context.Context, channelCode string) (bool, error) {
	exists, err := d.db.GameChannel.Query().
		Where(gamechannel.ChannelCodeEQ(channelCode)).
		Where(gamechannel.DeletedAtIsNil()).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("exist check failed: %w", err)
	}
	return exists, nil
}

// GetPublishedGameChannelList 获取已发布的游戏渠道列表（供分站同步）
func (d *GameChannelDAO) GetPublishedGameChannelList(ctx context.Context, channelCodes []string, offset, limit int64) ([]*ent.GameChannel, int, error) {
	if len(channelCodes) == 0 {
		return []*ent.GameChannel{}, 0, nil
	}

	query := d.db.GameChannel.Query().
		Where(gamechannel.ChannelCodeIn(channelCodes...)).
		Where(gamechannel.DeletedAtIsNil()).
		Where(gamechannel.StatusEQ(1))

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	channels, err := query.
		Order(gamechannel.BySortNo(), gamechannel.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return channels, total, nil
}

// GetGameChannelCodeList 获取游戏渠道code列表（用于前端筛选）
func (d *GameChannelDAO) GetGameChannelCodeList(ctx context.Context) ([]string, error) {
	channels, err := d.db.GameChannel.Query().
		Where(gamechannel.DeletedAtIsNil()).
		Order(gamechannel.BySortNo(), gamechannel.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	var codes []string
	for _, channel := range channels {
		codes = append(codes, channel.ChannelCode)
	}
	return codes, nil
}

// 根据渠道code获取游戏厂商数量、游戏数量
func (d *GameChannelDAO) GetProviderCountAndGameCountByChannelCode(ctx context.Context, channelCode string) (int, int, error) {
	providerCount, err := d.db.GameProvider.Query().
		Where(gameprovider.ChannelCodeEQ(channelCode)).
		Where(gameprovider.DeletedAtIsNil()).
		Count(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("query failed: %w", err)
	}

	gameCount, err := d.db.Game.Query().
		Where(game.ChannelCodeEQ(channelCode)).
		Where(game.DeletedAtIsNil()).
		Count(ctx)
	if err != nil {
		return providerCount, 0, fmt.Errorf("query failed: %w", err)
	}

	return providerCount, gameCount, nil
}

// UpdateCategoryList 更新渠道的分类列表
func (d *GameChannelDAO) UpdateCategoryList(ctx context.Context, channelID int64, categoryList []string) error {
	_, err := d.db.GameChannel.UpdateOneID(channelID).
		SetCategoryList(categoryList).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update category list failed: %w", err)
	}
	return nil
}

// GetGameChannelByMinSortNo 获取sort_no最小的渠道
func (d *GameChannelDAO) GetGameChannelByMinSortNo(ctx context.Context) (*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Where(gamechannel.DeletedAtIsNil()).
		Order(ent.Asc(gamechannel.FieldSortNo)).
		First(ctx)
}

func (d *GameChannelDAO) GetGameChannelBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Where(
			gamechannel.SortNoGTE(minSortNo),
			gamechannel.SortNoLTE(maxSortNo),
			gamechannel.DeletedAtIsNil(),
		).
		Order(gamechannel.BySortNo()).
		All(ctx)
}

func (d *GameChannelDAO) UpdateGameChannelSortNo(ctx context.Context, channelID int64, newSortNo int64) error {
	_, err := d.db.GameChannel.UpdateOneID(channelID).
		SetSortNo(newSortNo).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update sort no failed: %w", err)
	}
	return nil
}
