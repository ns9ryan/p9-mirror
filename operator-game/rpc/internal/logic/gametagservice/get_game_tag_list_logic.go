package gametagservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameTagListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameTagListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameTagListLogic {
	return &GetGameTagListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏标签列表
func (l *GetGameTagListLogic) GetGameTagList(in *operator_game.GetGameTagListRequest) (*operator_game.GetGameTagListResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameTagList] DAO Manager not available")
		return &operator_game.GetGameTagListResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	gts, total, err := l.svcCtx.DAOManager.GameTag.GetGameTagList(l.ctx, in)
	if err != nil {
		l.Errorf("[RPC GetGameTagList] query failed: %v", err)
		return &operator_game.GetGameTagListResp{
			Code:    500,
			Message: "failed to get game tag list: " + err.Error(),
		}, nil
	}

	var items []*operator_game.GameTagInfo
	for _, gt := range gts {
		items = append(items, &operator_game.GameTagInfo{
			Id:            gt.TagID,
			Name:          gt.Name,
			NameI18N:      gt.NameI18n,
			MatchKeywords: gt.MatchKeywords,
			Status:        int32(gt.Status),
			SortNo:        int32(gt.SortNo),
			CreatedAt:     gt.CreatedAt.UnixMilli(),
			UpdatedAt:     gt.UpdatedAt.UnixMilli(),
			UserCode:      gt.UserCode,
			UserName:      gt.UserName,
		})
	}

	return &operator_game.GetGameTagListResp{
		Code:     0,
		Message:  "ok",
		Items:    items,
		Total:    int64(total),
		Page:     in.Page,
		PageSize: in.PageSize,
	}, nil
}
