package gamechannelservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type PinTopGameChannelLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPinTopGameChannelLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameChannelLogic {
	return &PinTopGameChannelLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏渠道置顶
func (l *PinTopGameChannelLogic) PinTopGameChannel(in *platform_game.PinTopGameChannelRequest) (_ *platform_game.PinTopGameChannelResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.channel.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-channel", err)
			})()
		}
	}()

	l.Infof("[RPC PinTopGameChannel] received request: channel_code=%s", in.ChannelCode)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.PinTopGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询要置顶的渠道
	channelRecord, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, in.ChannelCode)
	if err != nil {
		l.Errorf("[RPC PinTopGameChannel] failed to get channel by code: %v", err)
		return &platform_game.PinTopGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ChannelCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: channelRecord.ChannelCode}
	// 记录原始数据
	snapshot.Before = map[string]any{"sortNo": channelRecord.SortNo}

	// 获取sort_no最小的第一条记录
	minSortChannel, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByMinSortNo(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameChannel] failed to get channel with min sort_no: %v", err)
		return &platform_game.PinTopGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}
	var newSortNo int64
	// 如果最小sort_no <= 1，则所有渠道重新排序
	if minSortChannel.SortNo <= 1 {
		l.Infof("[RPC PinTopGameChannel] min sort_no=%d <= 1, resetting all channels", minSortChannel.SortNo)

		// 获取所有渠道（按sort_no升序）
		allChannels, err := l.svcCtx.DAOManager.GameChannel.GetAllGameChannels(l.ctx)
		if err != nil {
			l.Errorf("[RPC PinTopGameChannel] failed to get all channels: %v", err)
			return &platform_game.PinTopGameChannelResp{
				Code:    constant.CodeInternalError,
				Message: err.Error(),
			}, nil
		}

		if len(allChannels) == 0 {
			return &platform_game.PinTopGameChannelResp{
				Code:    constant.CodeSuccess,
				Message: "No channels found",
			}, nil
		}

		// 重新排序
		for i, channel := range allChannels {
			newSortNo := int64(10001 + i)
			_, err := l.svcCtx.DB.GameChannel.UpdateOneID(channel.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
			if err != nil {
				l.Errorf("[RPC PinTopGameChannel] failed to update sort_no for channel id=%d: %v", channel.ID, err)
				return &platform_game.PinTopGameChannelResp{
					Code:    constant.CodeInternalError,
					Message: err.Error(),
				}, nil
			}
		}
		newSortNo = 10000
	} else {
		// 否则，把当前渠道的sort_no设置为 (最小sort_no - 1)
		newSortNo = minSortChannel.SortNo - 1
	}

	l.Infof("[RPC PinTopGameChannel] setting channel_code=%s sort_no to %d", in.ChannelCode, newSortNo)

	_, err = l.svcCtx.DB.GameChannel.UpdateOneID(channelRecord.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameChannel] failed to update channel: %v", err)
		return &platform_game.PinTopGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据
	snapshot.After = map[string]any{"sortNo": newSortNo}

	return &platform_game.PinTopGameChannelResp{
		Code:    constant.CodeSuccess,
		Message: "Channel " + channelRecord.ChannelCode + " pinned to top",
	}, nil
}
