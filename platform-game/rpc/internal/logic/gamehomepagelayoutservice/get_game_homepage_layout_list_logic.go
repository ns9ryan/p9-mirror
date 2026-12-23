package gamehomepagelayoutservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameHomepageLayoutListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameHomepageLayoutListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameHomepageLayoutListLogic {
	return &GetGameHomepageLayoutListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏首页版面列表
func (l *GetGameHomepageLayoutListLogic) GetGameHomepageLayoutList(in *platform_game.GetGameHomepageLayoutListRequest) (*platform_game.GetGameHomepageLayoutListResp, error) {
	l.Infof("[RPC GetGameHomepageLayoutList] received req: page=%d, page_size=%d", in.Page, in.PageSize)
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameHomepageLayoutList] DAO Manager not available")
		return &platform_game.GetGameHomepageLayoutListResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize

	layouts, total, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutList(
		l.ctx,
		in.GetCode(),
		int64(in.GetStatus()),
		offset,
		pageSize,
	)
	if err != nil {
		l.Errorf("[RPC GetGameHomepageLayoutList] query failed: %v", err)
		return &platform_game.GetGameHomepageLayoutListResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query failed: %v", err),
		}, nil
	}

	l.Infof("[RPC GetGameHomepageLayoutList] success: total=%d", total)
	return &platform_game.GetGameHomepageLayoutListResp{
		Code:     constant.CodeSuccess,
		Message:  "success",
		Items:    logic.GameHomepageLayoutModelToProtoList(layouts),
		Total:    int64(total),
		Page:     int32(page),
		PageSize: int32(pageSize),
	}, nil
}
