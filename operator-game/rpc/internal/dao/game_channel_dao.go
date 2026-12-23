package dao

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-game/rpc/ent"
	"oa.98ent.com/p9/operator-game/rpc/ent/gamechannel"
	"oa.98ent.com/p9/operator-game/rpc/ent/gameprovider"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type GameChannelDAO struct {
	db *ent.Client
}

func NewGameChannelDAO(db *ent.Client) *GameChannelDAO {
	return &GameChannelDAO{db: db}
}

// GetGameChannelByID 根据ID获取游戏渠道
func (d *GameChannelDAO) GetGameChannelByID(ctx context.Context, id int64) (*ent.GameChannel, error) {
	return d.db.GameChannel.Get(ctx, id)
}

// GetGameChannelByCode 根据Code获取游戏渠道
func (d *GameChannelDAO) GetGameChannelByCode(ctx context.Context, channelCode string) (*ent.GameChannel, error) {
	channel, err := d.db.GameChannel.Query().
		Where(gamechannel.ChannelCodeEQ(channelCode)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return channel, nil
}

// GetGameChannelList 获取游戏渠道列表
func (d *GameChannelDAO) GetGameChannelList(ctx context.Context, in *operator_game.GetGameChannelListRequest) ([]*ent.GameChannel, int, error) {
	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize
	query := d.db.GameChannel.Query()

	// 应用过滤条件
	if in.ChannelCode != "" {
		query = query.Where(gamechannel.ChannelCodeEQ(in.ChannelCode))
	} else if in.ProviderCode != "" {
		// 查询provider表中对应的channel code
		provider, err := d.db.GameProvider.Query().
			Where(gameprovider.ProviderCodeEQ(in.ProviderCode)).
			Only(ctx)
		channelCode := ""
		if err == nil && provider != nil {
			channelCode = provider.ChannelCode
			logx.Infof("Found provider with channel code: %s", channelCode)
		} else {
			logx.Infof("Provider not found for provider code: %s", in.ProviderCode)
			return []*ent.GameChannel{}, 0, nil
		}
		query = query.Where(gamechannel.ChannelCodeEQ(channelCode))
	}
	// 按分类过滤
	if in.CategoryCode != "" {
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("category_list ? ")
				b.Arg(in.CategoryCode)
			}))
		})
	}
	// 加载类型过滤
	if in.LoadType > 0 {
		query = query.Where(gamechannel.LoadTypeEQ(int64(in.LoadType)))
	}
	if in.Status > 0 {
		query = query.Where(gamechannel.StatusEQ(int64(in.Status)))
	}
	if in.Name != "" {
		query = query.Where(gamechannel.NameContains(in.Name))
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
		Order(ent.Asc(gamechannel.FieldSortNo)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}
	return result, total, nil
}

// UpdateGameChannel 更新游戏渠道
func (d *GameChannelDAO) UpdateGameChannel(ctx context.Context, id int64, sortNo, status int64) (*ent.GameChannel, error) {
	updater := d.db.GameChannel.UpdateOneID(id)

	if sortNo > 0 {
		updater = updater.SetSortNo(sortNo)
	}
	if status > 0 {
		updater = updater.SetStatus(status)
	}

	gc, err := updater.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game channel failed: %w", err)
	}
	return gc, nil
}

// CreateGameChannel 创建游戏渠道
func (d *GameChannelDAO) CreateGameChannel(ctx context.Context, channelCode string, name string, sortNo, loadType, status int64, categoryCodeList []string) (*ent.GameChannel, error) {
	gc, err := d.db.GameChannel.Create().
		SetChannelCode(channelCode).
		SetName(name).
		SetSortNo(sortNo).
		SetLoadType(loadType).
		SetStatus(status).
		SetCategoryList(categoryCodeList).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("create game channel failed: %w", err)
	}
	return gc, nil
}

// GetOrUpdateGameChannel 获取或更新游戏渠道（更新除了sortNo和status之外的所有字段）
func (d *GameChannelDAO) GetOrUpdateGameChannel(ctx context.Context, channelCode string, name string, sortNo, loadType, status int64, categoryCodeList []string) (*ent.GameChannel, error) {
	// 先查询是否存在
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	logx.Debugf("[渠道查询] 查询条件: channel_code=%s, operator_code=%s", channelCode, opCode)
	gc, err := d.db.GameChannel.Query().
		Where(gamechannel.ChannelCodeEQ(channelCode)).
		First(ctx)
	if err == nil && gc != nil {
		logx.Infof("游戏渠道 %s (ID %d, operator_code=%s), 已存在，准备更新", channelCode, gc.ID, gc.OperatorCode)
		// 存在则更新其他字段（除了sortNo和status）
		updater := d.db.GameChannel.UpdateOneID(gc.ID).SetLoadType(loadType).SetCategoryList(categoryCodeList)
		if name != "" {
			updater = updater.SetName(name)
		}
		result, err := updater.Save(ctx)
		if err != nil {
			logx.Errorf("游戏渠道更新失败: code=%s, id=%d, operator_code=%s, err=%v", channelCode, gc.ID, gc.OperatorCode, err)
			return nil, fmt.Errorf("update game channel failed: %w", err)
		}
		logx.Infof("游戏渠道更新成功: code=%s, id=%d, operator_code=%s", channelCode, result.ID, result.OperatorCode)
		return result, nil
	}

	logx.Infof("游戏渠道 %s 不存在，创建新的", channelCode)
	// 不存在则创建新的
	return d.CreateGameChannel(ctx, channelCode, name, sortNo, loadType, status, categoryCodeList)
}

// GetAllGameChannelList 获取所有游戏渠道
func (d *GameChannelDAO) GetAllGameChannelList(ctx context.Context) ([]*ent.GameChannel, error) {
	return d.db.GameChannel.Query().All(ctx)
}

// GetGameChannelCodeList 获取所有游戏渠道code列表（用于前端筛选）
func (d *GameChannelDAO) GetGameChannelCodeList(ctx context.Context) ([]string, error) {
	channels, err := d.db.GameChannel.Query().
		Order(ent.Asc(gamechannel.FieldSortNo), ent.Asc(gamechannel.FieldID)).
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

// DeleteGameChannelNotIn 删除不在给定编码集合中的游戏渠道
func (d *GameChannelDAO) DeleteGameChannelNotIn(ctx context.Context, channelCodeSet map[string]bool) (int, error) {
	// 查询该分站的所有渠道
	channels, err := d.db.GameChannel.Query().
		Select(gamechannel.FieldID, gamechannel.FieldChannelCode).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query game channels failed: %w", err)
	}

	// 找出需要删除的渠道
	var idsToDelete []int64
	for _, ch := range channels {
		if !channelCodeSet[ch.ChannelCode] {
			idsToDelete = append(idsToDelete, ch.ID)
		}
	}

	// 删除
	if len(idsToDelete) == 0 {
		return 0, nil
	}

	count, err := d.db.GameChannel.Delete().
		Where(gamechannel.IDIn(idsToDelete...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete game channels failed: %w", err)
	}

	return count, nil
}

// GetGameChannelByMinSortNo 获取 sort_no 最小的渠道记录
func (d *GameChannelDAO) GetGameChannelByMinSortNo(ctx context.Context) (*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Order(ent.Asc(gamechannel.FieldSortNo)).
		First(ctx)
}

// GetAllGameChannels 获取所有渠道列表（按 sort_no 升序）
func (d *GameChannelDAO) GetAllGameChannels(ctx context.Context) ([]*ent.GameChannel, error) {
	return d.db.GameChannel.Query().
		Order(ent.Asc(gamechannel.FieldSortNo)).
		All(ctx)
}

// GetGameChannelsBySortNoRange 根据排序号区间获取游戏渠道。
func (d *GameChannelDAO) GetGameChannelsBySortNoRange(ctx context.Context, minSortNo, maxSortNo int64) ([]*ent.GameChannel, error) {
	channels, err := d.db.GameChannel.Query().
		Where(
			gamechannel.SortNoGTE(minSortNo),
			gamechannel.SortNoLTE(maxSortNo),
		).
		Order(gamechannel.BySortNo()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query game channels by sort no range failed: %w", err)
	}
	return channels, nil
}

// UpdateGameChannelSortNo 更新指定游戏渠道的排序号。
func (d *GameChannelDAO) UpdateGameChannelSortNo(ctx context.Context, id int64, sortNo int64) (*ent.GameChannel, error) {
	updated, err := d.db.GameChannel.UpdateOneID(id).
		SetSortNo(sortNo).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update game channel sort no failed: id=%d, sort_no=%d: %w", id, sortNo, err)
	}
	return updated, nil
}
