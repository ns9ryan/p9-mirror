package dao

import "oa.98ent.com/p9/platform-game/rpc/ent"

// Manager 数据库访问对象管理器
type Manager struct {
	DB                     *ent.Client
	GameCategory           *GameCategoryDAO
	GameChannel            *GameChannelDAO
	GameProvider           *GameProviderDAO
	Game                   *GameDAO
	GameTag                *GameTagDAO
	GameSyncCheckpoint     *GameSyncCheckpointDAO
	GameHomepageLayout     *GameHomepageLayoutDAO
	OperatorGameAllocation *OperatorResourceAllocationDAO
}

// NewManager 创建 DAO 管理器
func NewManager(db *ent.Client) *Manager {
	return &Manager{
		DB:                     db,
		GameCategory:           NewGameCategoryDAO(db),
		GameChannel:            NewGameChannelDAO(db),
		GameProvider:           NewGameProviderDAO(db),
		Game:                   NewGameDAO(db),
		GameTag:                NewGameTagDAO(db),
		GameSyncCheckpoint:     NewGameSyncCheckpointDAO(db),
		GameHomepageLayout:     NewGameHomepageLayoutDAO(db),
		OperatorGameAllocation: NewOperatorResourceAllocationDAO(db),
	}
}
