package gamehomepagelayoutservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameCatalogListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameCatalogListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameCatalogListLogic {
	return &GetGameCatalogListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏目录 - 返回所有激活状态的首页版面code列表和游戏标签列表
func (l *GetGameCatalogListLogic) GetGameCatalogList(in *operator_game.GetGameCatalogRequest) (*operator_game.GetGameCatalogResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameCatalogList] DAO Manager not available")
		return &operator_game.GetGameCatalogResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 获取所有激活状态的首页版面 code 列表
	homepageCodes, err := l.svcCtx.DAOManager.GameHomepageLayout.GetActiveGameHomepageLayoutCodes(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetGameCatalogList] query homepage layout codes failed: %v", err)
		return &operator_game.GetGameCatalogResp{
			Code:    500,
			Message: "failed to get homepage layout codes: " + err.Error(),
		}, nil
	}

	// 获取所有激活状态的游戏标签列表
	gameTags, err := l.svcCtx.DAOManager.GameTag.GetActiveGameTagList(l.ctx)
	if err != nil {
		l.Errorf("[RPC GetGameCatalogList] query game tags failed: %v", err)
		return &operator_game.GetGameCatalogResp{
			Code:    500,
			Message: "failed to get game tags: " + err.Error(),
		}, nil
	}

	// 转换游戏标签为 proto 格式
	var tags []*operator_game.GameTag
	for _, tag := range gameTags {
		tags = append(tags, &operator_game.GameTag{
			Id:       tag.ID,
			Name:     tag.Name,
			NameI18N: tag.NameI18n,
		})
	}

	return &operator_game.GetGameCatalogResp{
		Code:          0,
		Message:       "ok",
		HomepageCodes: homepageCodes,
		GameTags:      tags,
	}, nil
}
