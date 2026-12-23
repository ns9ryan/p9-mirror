package gametagservicelogic

import (
	"context"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameTagRelationDetailLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameTagRelationDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameTagRelationDetailLogic {
	return &GetGameTagRelationDetailLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏标签关联关系详情（包含 provider settings 和 game_codes）
func (l *GetGameTagRelationDetailLogic) GetGameTagRelationDetail(in *platform_game.GetGameTagRelationDetailRequest) (*platform_game.GetGameTagRelationDetailResp, error) {
	_ = in
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.GetGameTagRelationDetailResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}
	tagID := in.TagId
	tagGameRelations, err := l.svcCtx.DAOManager.GameTag.GetGameRelations(l.ctx, tagID)
	if err != nil {
		l.Errorf("[GetGameTagRelationDetail] get game relations failed: %v", err)
		return &platform_game.GetGameTagRelationDetailResp{
			Code:    constant.CodeInternalError,
			Message: "get game relations failed",
		}, nil
	}

	// category -> provider -> gameCode set
	providerCodeSet := make(map[string]struct{})
	gameCodeSet := make(map[string]struct{})

	for _, tagGameRelation := range tagGameRelations {
		if tagGameRelation == nil {
			continue
		}

		if tagGameRelation.CategoryCode == "" {
			continue
		}
		if tagGameRelation.ProviderCode == "" {
			continue
		}
		if tagGameRelation.GameCode == "" {
			continue
		}
		providerCodeSet[tagGameRelation.ProviderCode] = struct{}{}
		gameCodeSet[tagGameRelation.GameCode] = struct{}{}
	}
	providerMap := make(map[string]*platform_game.GameProviderSettings)
	providerCodes := make([]string, 0, len(providerCodeSet))
	for code := range providerCodeSet {
		providerCodes = append(providerCodes, code)
	}
	gameCodes := make([]string, 0, len(gameCodeSet))
	for code := range gameCodeSet {
		gameCodes = append(gameCodes, code)
	}
	providers, err := l.svcCtx.DAOManager.GameProvider.GetGameProvidersByCodes(l.ctx, providerCodes)
	if err != nil {
		l.Errorf("[GetGameTagRelationDetail] get game providers failed: %v", err)
		return &platform_game.GetGameTagRelationDetailResp{
			Code:    constant.CodeInternalError,
			Message: "get game providers failed",
		}, nil
	}
	for _, provider := range providers {
		if provider == nil || provider.ProviderCode == "" {
			continue
		}
		providerMap[provider.ProviderCode] = provider.Settings
	}
	gameNameMap := make(map[string]string)
	games, err := l.svcCtx.DAOManager.Game.GetGamesByCodes(l.ctx, gameCodes)
	if err != nil {
		l.Errorf("[GetGameTagRelationDetail] get games failed: %v", err)
		return &platform_game.GetGameTagRelationDetailResp{
			Code:    constant.CodeInternalError,
			Message: "get games failed",
		}, nil
	}
	for _, game := range games {
		if game == nil || game.GameCode == "" {
			continue
		}
		gameNameMap[game.GameCode] = game.Name
	}

	gameRelations, err := buildGameRelationsBatchFromDB(tagGameRelations, tagID, providerMap, gameNameMap)
	if err != nil {
		l.Errorf("[GetGameTagRelationDetail] build game relations failed: %v", err)
		return &platform_game.GetGameTagRelationDetailResp{
			Code:    constant.CodeInternalError,
			Message: "build game relations failed",
		}, nil
	}

	return &platform_game.GetGameTagRelationDetailResp{
		Code:    constant.CodeSuccess,
		Message: "success",
		Items:   gameRelations,
	}, nil
}

func buildGameRelationsBatchFromDB(relations []*ent.GameTagRelation, tagID int64, providerMap map[string]*platform_game.GameProviderSettings, gameNameMap map[string]string) ([]*platform_game.TagGameRelationDetail, error) {
	if tagID == 0 {
		return []*platform_game.TagGameRelationDetail{}, nil
	}

	categoryMap := make(map[string]map[string]map[string]struct{})

	for _, rel := range relations {
		if categoryMap[rel.CategoryCode] == nil {
			categoryMap[rel.CategoryCode] = make(map[string]map[string]struct{})
		}
		if categoryMap[rel.CategoryCode][rel.ProviderCode] == nil {
			categoryMap[rel.CategoryCode][rel.ProviderCode] = make(map[string]struct{})
		}
		categoryMap[rel.CategoryCode][rel.ProviderCode][rel.GameCode] = struct{}{}
	}

	// 构建返回结构
	tagRelations := make([]*platform_game.TagGameRelationDetail, 0, len(categoryMap))

	// 按 category_code 排序
	var categoryCodes []string
	for code := range categoryMap {
		categoryCodes = append(categoryCodes, code)
	}

	for _, categoryCode := range categoryCodes {
		tagRelation := &platform_game.TagGameRelationDetail{
			CategoryCode: categoryCode,
			ProviderList: make([]*platform_game.TagGameProviderDetail, 0),
		}

		// 按 provider_code 排序
		var providerCodes []string
		for pCode := range categoryMap[categoryCode] {
			providerCodes = append(providerCodes, pCode)
		}

		for _, providerCode := range providerCodes {
			provider := &platform_game.TagGameProviderDetail{
				ProviderCode: providerCode,
				GameList:     make([]*platform_game.GameName, 0),
			}

			// 按 game_code 排序
			var gameNameList []*platform_game.GameName
			for gameCode := range categoryMap[categoryCode][providerCode] {
				if name, ok := gameNameMap[gameCode]; ok {
					gameNameList = append(gameNameList, &platform_game.GameName{
						Code: gameCode,
						Name: name,
					})
				} else {
					gameNameList = append(gameNameList, &platform_game.GameName{
						Code: gameCode,
						Name: gameCode,
					})
				}
			}
			provider.GameList = gameNameList
			if settings, ok := providerMap[providerCode]; ok {
				provider.ProviderSettings = settings
			}
			tagRelation.ProviderList = append(tagRelation.ProviderList, provider)
		}

		tagRelations = append(tagRelations, tagRelation)
	}
	if len(tagRelations) == 0 {
		return []*platform_game.TagGameRelationDetail{}, nil
	}
	return tagRelations, nil
}
