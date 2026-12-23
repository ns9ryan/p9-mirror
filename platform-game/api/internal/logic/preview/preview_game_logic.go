// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package preview

import (
	"context"
	"fmt"
	"time"

	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type PreviewGameLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPreviewGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PreviewGameLogic {
	return &PreviewGameLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PreviewGameLogic) PreviewGame(req *types.SyncPreviewReq) (resp *types.SyncPreviewResp, err error) {
	l.Infof("[API PreviewGame] received sync preview request")

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API PreviewGame] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platformgame.SyncPreviewRequest{
		ObjectType: "game",
		Page:       req.Page,
		PageSize:   req.PageSize,
		IsSkip:     req.IsSkip,
	}

	client := l.svcCtx.GameGrpcClient.GetSyncServiceClient()

	// 为 SyncPreview 创建单独的 context，设置 60 秒超时
	syncCtx, cancel := context.WithTimeout(l.ctx, 60*time.Second)
	defer cancel()

	grpcResp, err := client.SyncPreview(syncCtx, grpcReq)
	if err != nil {
		l.Errorf("[API PreviewGame] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API PreviewGame] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API PreviewGame] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.SyncPreviewResp{
		Stats: types.SyncStats{
			RemoteTotal: int64(grpcResp.Stats.RemoteTotal),
			LocalTotal:  int64(grpcResp.Stats.LocalTotal),
			CreateTotal: int64(grpcResp.Stats.CreateTotal),
			UpdateTotal: int64(grpcResp.Stats.UpdateTotal),
		},
	}

	// 转换 diffs
	var allDiffs []types.SyncDiff
	if grpcResp.Diffs != nil && len(grpcResp.Diffs) > 0 {
		allDiffs = make([]types.SyncDiff, 0, len(grpcResp.Diffs))
		for _, diff := range grpcResp.Diffs {
			allDiffs = append(allDiffs, types.SyncDiff{
				ObjectType:   diff.ObjectType,
				ObjectID:     diff.ObjectNumericId,
				ObjectCode:   diff.ObjectCode,
				Action:       diff.Action,
				RemoteID:     diff.RemoteId,
				RemoteCode:   diff.RemoteCode,
				Reason:       diff.Reason,
				ConflictType: diff.ConflictType,
			})
		}
	} else {
		allDiffs = make([]types.SyncDiff, 0)
	}

	// 处理分页和过滤
	page := req.Page
	pageSize := req.PageSize
	// isSkip := req.IsSkip

	// 设置默认值
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}

	// 执行分页和过滤
	// paginatedDiffs, totalCount, totalPage := PaginateAndFilterDiffs(allDiffs, page, pageSize, isSkip)

	resp.Diffs = allDiffs
	resp.Page = page
	resp.PageSize = pageSize
	resp.TotalCount = int64(grpcResp.Stats.DiffTotal)
	resp.TotalPage = (int64(grpcResp.Stats.DiffTotal) + pageSize - 1) / pageSize

	l.Infof("[API PreviewGame] success: remoteTotal=%d, localTotal=%d, createTotal=%d, updateTotal=%d, page=%d, pageSize=%d, filtered=%d, totalPage=%d",
		grpcResp.Stats.RemoteTotal, grpcResp.Stats.LocalTotal, grpcResp.Stats.CreateTotal, grpcResp.Stats.UpdateTotal, page, pageSize, grpcResp.Stats.DiffTotal, resp.TotalPage)
	return resp, nil
}
