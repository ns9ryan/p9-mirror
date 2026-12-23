package gamehomepagelayoutservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-game/rpc/internal/constant"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameHomepageLayoutByCodeLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameHomepageLayoutByCodeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameHomepageLayoutByCodeLogic {
	return &GetGameHomepageLayoutByCodeLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 根据 code 获取单个首页版面
func (l *GetGameHomepageLayoutByCodeLogic) GetGameHomepageLayoutByCode(in *operator_game.GetGameHomepageLayoutByCodeRequest) (*operator_game.GetGameHomepageLayoutByCodeResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameHomepageLayoutByCode] DAO Manager not available")
		return &operator_game.GetGameHomepageLayoutByCodeResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	l.Infof("[RPC GetGameHomepageLayoutByCode] operator code: %s", operatorCode)
	ghl, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByCode(l.ctx, in.Code)
	if err != nil {
		l.Errorf("[RPC GetGameHomepageLayoutByCode] query failed: %v", err)
		return &operator_game.GetGameHomepageLayoutByCodeResp{
			Code:    500,
			Message: "failed to get game homepage layout: " + err.Error(),
		}, nil
	}
	sections := []*operator_game.Section{}
	for _, section := range ghl.Sections {
		gameList := []*operator_game.SectionGame{}
		// 遍历每个 section 的游戏列表，根据游戏code获取游戏信息
		if section.Games != nil && len(section.Games) > 0 {
			for _, game := range section.Games {
				gameData, _ := l.svcCtx.DAOManager.Game.GetGameByCode(l.ctx, game.GameCode)
				if gameData != nil {
					game.Image = gameData.ImageURL
					game.Name = gameData.Name
					gameList = append(gameList, game)
					// 根据 gameData.provider_code 查询对应厂商信息
					if gameData.ProviderCode != "" {
						providerData, _ := l.svcCtx.DAOManager.GameProvider.GetGameProviderByCode(l.ctx, gameData.ProviderCode)
						if providerData != nil && providerData.Settings != nil {
							game.AllowedCountries = providerData.Settings.AllowedCountries
							game.BlockedCountries = providerData.Settings.BlockedCountries
						}
					}
				} else {
					l.Errorf("[RPC GetGameHomepageLayoutList] game not found: %s", game.GameCode)
				}
			}
			if len(gameList) == 0 {
				continue
			}
			if section.Status != constant.SectionStatusActive {
				continue
			}
			section.Games = gameList
			sections = append(sections, section)
		}
	}
	return &operator_game.GetGameHomepageLayoutByCodeResp{
		Code:    0,
		Message: "ok",
		Data: &operator_game.GameHomepageLayoutInfo{
			Id:        ghl.ID,
			Code:      ghl.Code,
			Status:    int32(ghl.Status),
			Sections:  sections,
			UserCode:  ghl.UserCode,
			UserName:  ghl.UserName,
			CreatedAt: ghl.CreatedAt.UnixMilli(),
			UpdatedAt: ghl.UpdatedAt.UnixMilli(),
		},
	}, nil
}
