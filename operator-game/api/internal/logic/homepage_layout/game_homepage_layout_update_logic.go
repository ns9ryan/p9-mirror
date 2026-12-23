// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

import (
	"context"

	"oa.98ent.com/p9/operator-game/api/internal/logic"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GameHomepageLayoutUpdateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameHomepageLayoutUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameHomepageLayoutUpdateLogic {
	return &GameHomepageLayoutUpdateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameHomepageLayoutUpdateLogic) GameHomepageLayoutUpdate(req *types.GameHomepageLayoutUpdateReq) (resp *types.GameHomepageLayoutResp, err error) {
	// 转换请求中的 Sections
	var pbSections []*pb.Section
	for _, section := range req.Sections {
		pbSection := &pb.Section{
			SectionCode:   section.SectionCode,
			ComponentType: section.ComponentType,
			NameI18N:      section.NameI18n,
			SortNo:        section.SortNo,
			Status:        section.Status,
		}

		// 转换 Config
		for _, config := range section.Config {
			pbConfig := &pb.SectionConfig{
				DoubleDisplay: config.DoubleDisplay,
			}
			if config.ExclusiveProvider != nil {
				pbConfig.ExclusiveProvider = &pb.ExclusiveProviderSetting{
					Image:        config.ExclusiveProvider.Image,
					CategoryCode: config.ExclusiveProvider.CategoryCode,
					ProviderCode: config.ExclusiveProvider.ProviderCode,
					ChannelCode:  config.ExclusiveProvider.ChannelCode,
					GameCode:     config.ExclusiveProvider.GameCode,
					Status:       config.ExclusiveProvider.Status,
				}
			}
			pbSection.Config = append(pbSection.Config, pbConfig)
		}

		// 转换 Games
		for _, game := range section.Games {
			pbSection.Games = append(pbSection.Games, &pb.SectionGame{
				GameCode: game.GameCode,
				SortNo:   game.SortNo,
			})
		}

		// 转换 Activities
		for _, activity := range section.Activities {
			pbSection.Activities = append(pbSection.Activities, &pb.SectionActivity{
				ActivityId: activity.ActivityId,
				SortNo:     activity.SortNo,
			})
		}

		pbSections = append(pbSections, pbSection)
	}

	// 构建 RPC 请求
	pbReq := &pb.UpdateGameHomepageLayoutRequest{
		Id:       req.ID,
		Status:   int32(req.Status),
		Sections: pbSections,
	}

	// 调用 RPC 服务
	pbResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameHomepageLayoutServiceClient().UpdateGameHomepageLayout(l.ctx, pbReq)
	if err != nil {
		l.Errorf("UpdateGameHomepageLayout failed: %v", err)
		return nil, err
	}

	// 转换响应数据
	return logic.GameHomepageLayoutProtoToResponse(l.ctx, pbResp.Data), nil
}
