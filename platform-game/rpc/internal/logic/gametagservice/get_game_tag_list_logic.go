package gametagservicelogic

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
func (l *GetGameTagListLogic) GetGameTagList(in *platform_game.GetGameTagListRequest) (*platform_game.GetGameTagListResp, error) {
	l.Infof("[RPC GetGameTagList] received req: page=%d, page_size=%d, tag_name=%s", in.Page, in.PageSize, in.Name)
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameTagList] DAO Manager not available")
		return &platform_game.GetGameTagListResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize

	tags, total, err := l.svcCtx.DAOManager.GameTag.GetGameTagList(
		l.ctx,
		in.GetName(),
		int32(in.GetStatus()),
		int32(in.GetIsDeleted()),
		offset,
		pageSize,
	)
	if err != nil {
		l.Errorf("[RPC GetGameTagList] query failed: %v", err)
		return &platform_game.GetGameTagListResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query failed: %v", err),
		}, nil
	}

	l.Infof("[RPC GetGameTagList] success: total=%d", total)
	return &platform_game.GetGameTagListResp{
		Code:     constant.CodeSuccess,
		Message:  "success",
		Items:    logic.GameTagModelToProtoList(l.svcCtx, l.ctx, tags),
		Total:    total,
		Page:     int32(page),
		PageSize: int32(pageSize),
	}, nil
}
