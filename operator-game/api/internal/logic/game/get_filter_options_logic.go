// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package game

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/api/internal/constant"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	"oa.98ent.com/p9/operator-game/api/internal/utils"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetFilterOptionsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetFilterOptionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetFilterOptionsLogic {
	return &GetFilterOptionsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetFilterOptionsLogic) GetFilterOptions() (resp *types.GetFilterOptionsResp, err error) {
	l.Infof("[API GetFilterOptions] received req")

	if l.svcCtx == nil || l.svcCtx.OperatorGameGrpcClient == nil {
		l.Errorf("[API GetFilterOptions] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	// 调用 RPC 获取 code 列表
	grpcReq := &pb.GetFilterOptionsRequest{}
	grpcResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameServiceClient().GetFilterOptions(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GetFilterOptions] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GetFilterOptions] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	// 转换 code 列表为 {code: translated_text} 格式
	categoryList := make([]types.FilterOption, 0, len(grpcResp.CategoryCodes))
	for _, code := range grpcResp.CategoryCodes {
		categoryNameKey := fmt.Sprintf("%s.%s.name", constant.CategoryBiz, code)
		name := utils.TGOperatorGame(l.ctx, categoryNameKey)
		categoryList = append(categoryList, types.FilterOption{Code: code, Name: name})
	}

	providerList := make([]types.FilterOption, 0, len(grpcResp.ProviderCodes))
	for _, code := range grpcResp.ProviderCodes {
		providerNameKey := fmt.Sprintf("%s.%s.name", constant.ProviderBiz, code)
		name := utils.TGOperatorGame(l.ctx, providerNameKey)
		providerList = append(providerList, types.FilterOption{Code: code, Name: name})
	}

	channelList := make([]types.FilterOption, 0, len(grpcResp.ChannelCodes))
	for _, code := range grpcResp.ChannelCodes {
		channelNameKey := fmt.Sprintf("%s.%s.name", constant.ChannelBiz, code)
		name := utils.TGOperatorGame(l.ctx, channelNameKey)
		channelList = append(channelList, types.FilterOption{Code: code, Name: name})
	}

	resp = &types.GetFilterOptionsResp{
		Category: categoryList,
		Provider: providerList,
		Channel:  channelList,
	}

	l.Infof("[API GetFilterOptions] success: categories=%d, providers=%d, channels=%d",
		len(categoryList), len(providerList), len(channelList))
	return resp, nil
}
