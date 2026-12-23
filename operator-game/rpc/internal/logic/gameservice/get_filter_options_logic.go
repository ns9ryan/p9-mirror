package gameservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/rpc/internal/constant"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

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
func (l *GetFilterOptionsLogic) GetFilterOptions(in *operator_game.GetFilterOptionsRequest) (*operator_game.GetFilterOptionsResp, error) {
	l.Infof("[RPC GetFilterOptions] received req")
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetFilterOptions] DAO Manager not available")
		return &operator_game.GetFilterOptionsResp{
			Code:    int32(constant.CodeInternalError),
			Message: "DAO Manager not available",
		}, nil
	}

	// 获取分类code列表
	categoryCodes, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query category codes failed: %v", err)
		return &operator_game.GetFilterOptionsResp{
			Code:    int32(constant.CodeInternalError),
			Message: fmt.Sprintf("query category codes failed: %v", err),
		}, nil
	}

	// 获取厂商code列表
	providerCodes, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query provider codes failed: %v", err)
		return &operator_game.GetFilterOptionsResp{
			Code:    int32(constant.CodeInternalError),
			Message: fmt.Sprintf("query provider codes failed: %v", err),
		}, nil
	}

	// 获取渠道code列表
	channelCodes, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelCodeList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetFilterOptions] query channel codes failed: %v", err)
		return &operator_game.GetFilterOptionsResp{
			Code:    int32(constant.CodeInternalError),
			Message: fmt.Sprintf("query channel codes failed: %v", err),
		}, nil
	}

	l.Infof("[RPC GetFilterOptions] success: categories=%d, providers=%d, channels=%d",
		len(categoryCodes), len(providerCodes), len(channelCodes))

	return &operator_game.GetFilterOptionsResp{
		Code:          int32(constant.CodeSuccess),
		Message:       "success",
		CategoryCodes: categoryCodes,
		ProviderCodes: providerCodes,
		ChannelCodes:  channelCodes,
	}, nil
}
