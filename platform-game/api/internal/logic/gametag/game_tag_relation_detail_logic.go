// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package gametag

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/logic"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GameTagRelationDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagRelationDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagRelationDetailLogic {
	return &GameTagRelationDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagRelationDetailLogic) GameTagRelationDetail(req *types.GameTagRelationDetailReq) (resp *types.GameTagRelationDetailResp, err error) {
	l.Infof("[API GameTagRelationDetail] received req: tag_id=%d", req.TagId)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Errorf("[API GameTagRelationDetail] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.GetGameTagRelationDetailRequest{
		TagId: req.TagId,
	}

	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameTagServiceClient().GetGameTagRelationDetail(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagRelationDetail] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameTagRelationDetail] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	// 转换 proto 消息为 API 响应类型
	items := make([]types.TagGameRelationDetail, 0, len(grpcResp.Items))
	for _, relation := range grpcResp.Items {
		providerList := make([]types.TagGameProviderDetail, 0, len(relation.ProviderList))
		for _, provider := range relation.ProviderList {
			gameList := make([]types.GameName, 0, len(provider.GameList))
			for _, game := range provider.GameList {
				gameList = append(gameList, types.GameName{
					Code: game.Code,
					Name: game.Name,
				})
			}

			providerDetail := types.TagGameProviderDetail{
				ProviderCode: provider.ProviderCode,
				GameList:     gameList,
			}
			if provider.ProviderSettings != nil {
				providerDetail.ProviderSettings = logic.ProviderSettingsProtoToResponse(l.ctx, provider.ProviderSettings)
			}
			providerList = append(providerList, providerDetail)
		}

		relationDetail := types.TagGameRelationDetail{
			CategoryCode: relation.CategoryCode,
			ProviderList: providerList,
		}
		items = append(items, relationDetail)
	}

	resp = &types.GameTagRelationDetailResp{
		Code:    grpcResp.Code,
		Message: grpcResp.Message,
		Items:   items,
	}

	l.Infof("[API GameTagRelationDetail] query success: items=%d", len(items))
	return resp, nil
}
