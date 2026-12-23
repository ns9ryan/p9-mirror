package gameservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetFilterOptionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetFilterOptionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetFilterOptionsLogic {
	return &GetFilterOptionsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取筛选选项（分类、厂商、渠道的code列表）
func (l *GetFilterOptionsLogic) GetFilterOptions(in *platformgame.GetFilterOptionsRequest) (*platformgame.GetFilterOptionsResp, error) {
	l.Infof("[RPC GetFilterOptions] received req")
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetFilterOptions] DAO Manager not available")
		return &platformgame.GetFilterOptionsResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 获取分类code列表
	categoryCodes, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query category codes failed: %v", err)
		return &platformgame.GetFilterOptionsResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query category codes failed: %v", err),
		}, nil
	}

	// 获取厂商code列表
	providerCodes, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query provider codes failed: %v", err)
		return &platformgame.GetFilterOptionsResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query provider codes failed: %v", err),
		}, nil
	}

	// 获取渠道code列表
	channelCodes, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query channel codes failed: %v", err)
		return &platformgame.GetFilterOptionsResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query channel codes failed: %v", err),
		}, nil
	}

	l.Infof("[RPC GetFilterOptions] success: categories=%d, providers=%d, channels=%d",
		len(categoryCodes), len(providerCodes), len(channelCodes))

	return &platformgame.GetFilterOptionsResp{
		Code:          constant.CodeSuccess,
		Message:       "success",
		CategoryCodes: categoryCodes,
		ProviderCodes: providerCodes,
		ChannelCodes:  channelCodes,
	}, nil
}
