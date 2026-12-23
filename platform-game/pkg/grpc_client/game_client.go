package grpc_client

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/platform-game/rpc/client/gamecategoryservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gamechannelservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gamehomepagelayoutservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gameproviderservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gameservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gamesynccheckpointservice"
	"oa.98ent.com/p9/platform-game/rpc/client/gametagservice"
	"oa.98ent.com/p9/platform-game/rpc/client/operatorgameallocationservice"
	"oa.98ent.com/p9/platform-game/rpc/client/syncservice"
)

// ClientManager gRPC客户端管理器
type GameClientManager struct {
	gameServiceClient               gameservice.GameService
	gameCategoryServiceClient       gamecategoryservice.GameCategoryService
	gameProviderServiceClient       gameproviderservice.GameProviderService
	gameChannelServiceClient        gamechannelservice.GameChannelService
	gameHomepageLayoutServiceClient gamehomepagelayoutservice.GameHomepageLayoutService
	gameSyncCheckpointServiceClient gamesynccheckpointservice.GameSyncCheckpointService
	syncServiceClient               syncservice.SyncService
	gameTagServiceClient            gametagservice.GameTagService

	operatorGameAllocationServiceClient operatorgameallocationservice.OperatorGameAllocationService
}

// 创建新的游戏gRPC客户端管理器
func NewGameClientManager(cfg zrpc.RpcClientConf) (*GameClientManager, error) {
	logx.Infof("create version 1.0.0 game client manager")
	client := zrpc.MustNewClient(
		cfg,
		zrpc.WithUnaryClientInterceptor(UnaryClientInterceptor),
	)

	return &GameClientManager{
		gameServiceClient:                   gameservice.NewGameService(client),
		gameCategoryServiceClient:           gamecategoryservice.NewGameCategoryService(client),
		gameProviderServiceClient:           gameproviderservice.NewGameProviderService(client),
		gameChannelServiceClient:            gamechannelservice.NewGameChannelService(client),
		gameHomepageLayoutServiceClient:     gamehomepagelayoutservice.NewGameHomepageLayoutService(client),
		gameSyncCheckpointServiceClient:     gamesynccheckpointservice.NewGameSyncCheckpointService(client),
		syncServiceClient:                   syncservice.NewSyncService(client),
		gameTagServiceClient:                gametagservice.NewGameTagService(client),
		operatorGameAllocationServiceClient: operatorgameallocationservice.NewOperatorGameAllocationService(client),
	}, nil
}

// GetGameServiceClient 获取游戏服务客户端
func (cm *GameClientManager) GetGameServiceClient() gameservice.GameService {
	return cm.gameServiceClient
}

// GetGameCategoryServiceClient 获取游戏分类服务客户端
func (cm *GameClientManager) GetGameCategoryServiceClient() gamecategoryservice.GameCategoryService {
	return cm.gameCategoryServiceClient
}

// GetGameProviderServiceClient 获取游戏供应商服务客户端
func (cm *GameClientManager) GetGameProviderServiceClient() gameproviderservice.GameProviderService {
	return cm.gameProviderServiceClient
}

// GetGameChannelServiceClient 获取游戏渠道服务客户端
func (cm *GameClientManager) GetGameChannelServiceClient() gamechannelservice.GameChannelService {
	return cm.gameChannelServiceClient
}

// GetGameSyncCheckpointServiceClient 获取游戏同步检查点服务客户端
func (cm *GameClientManager) GetGameSyncCheckpointServiceClient() gamesynccheckpointservice.GameSyncCheckpointService {
	return cm.gameSyncCheckpointServiceClient
}

// GetSyncServiceClient 获取同步服务客户端
func (cm *GameClientManager) GetSyncServiceClient() syncservice.SyncService {
	return cm.syncServiceClient
}

// GetGameHomepageLayoutServiceClient 获取游戏首页布局服务客户端
func (cm *GameClientManager) GetGameHomepageLayoutServiceClient() gamehomepagelayoutservice.GameHomepageLayoutService {
	return cm.gameHomepageLayoutServiceClient
}

// GetGameTagServiceClient 获取游戏标签服务客户端
func (cm *GameClientManager) GetGameTagServiceClient() gametagservice.GameTagService {
	return cm.gameTagServiceClient
}

// GetOperatorGameAllocationServiceClient 获取运营商游戏分配服务客户端
func (cm *GameClientManager) GetOperatorGameAllocationServiceClient() operatorgameallocationservice.OperatorGameAllocationService {
	return cm.operatorGameAllocationServiceClient
}
