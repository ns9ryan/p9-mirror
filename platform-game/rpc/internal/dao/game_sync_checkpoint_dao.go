package dao

import (
	"context"
	"fmt"
	"time"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/gamesynccheckpoint"
)

type GameSyncCheckpointDAO struct {
	db *ent.Client
}

func NewGameSyncCheckpointDAO(db *ent.Client) *GameSyncCheckpointDAO {
	return &GameSyncCheckpointDAO{
		db: db,
	}
}

// GetGameSyncCheckpointByID 根据ID获取同步检查点
func (d *GameSyncCheckpointDAO) GetGameSyncCheckpointByID(ctx context.Context, id int64) (*ent.GameSyncCheckpoint, error) {
	return d.db.GameSyncCheckpoint.Query().
		Where(gamesynccheckpoint.IDEQ(id)).
		Only(ctx)
}

// GetGameSyncCheckpointList 获取同步检查点列表
func (d *GameSyncCheckpointDAO) GetGameSyncCheckpointList(ctx context.Context, offset, limit int64) ([]*ent.GameSyncCheckpoint, int, error) {
	query := d.db.GameSyncCheckpoint.Query()

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	checkpoints, err := query.
		Order(gamesynccheckpoint.ByID()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return checkpoints, total, nil
}

func (d *GameSyncCheckpointDAO) CreateGameSyncCheckpoint(ctx context.Context, checkpoint *ent.GameSyncCheckpoint) (*ent.GameSyncCheckpoint, error) {
	return d.db.GameSyncCheckpoint.Create().
		SetSyncScope(checkpoint.SyncScope).
		SetSyncStatus(checkpoint.SyncStatus).
		SetCheckpointValue(checkpoint.CheckpointValue).
		SetProgress(checkpoint.Progress).
		SetRemoteTotal(checkpoint.RemoteTotal).
		SetLocalTotal(checkpoint.LocalTotal).
		SetCreatedCount(checkpoint.CreatedCount).
		SetUpdatedCount(checkpoint.UpdatedCount).
		SetDeletedCount(checkpoint.DeletedCount).
		SetFailedCount(checkpoint.FailedCount).
		SetCreatedAt(checkpoint.CreatedAt).
		SetUpdatedAt(checkpoint.UpdatedAt).
		SetLastErrorMessage(checkpoint.LastErrorMessage).
		SetLastSuccessAt(checkpoint.LastSuccessAt).
		SetLastSyncAt(checkpoint.LastSyncAt).
		Save(ctx)
}

func (d *GameSyncCheckpointDAO) UpdateGameSyncCheckpoint(ctx context.Context, updates map[string]interface{}) (*ent.GameSyncCheckpoint, error) {
	update := d.db.GameSyncCheckpoint.UpdateOneID(updates["ID"].(int64))

	// 动态应用更新
	for key, value := range updates {
		switch key {
		case "SyncScope":
			if val, ok := value.(string); ok {
				update = update.SetSyncScope(val)
			}
		case "SyncStatus":
			if val, ok := value.(int64); ok {
				update = update.SetSyncStatus(val)
			}
		case "CheckpointValue":
			if val, ok := value.(string); ok {
				update = update.SetCheckpointValue(val)
			}
		case "Progress":
			if val, ok := value.(int64); ok {
				update = update.SetProgress(val)
			}
		case "RemoteTotal":
			if val, ok := value.(int64); ok {
				update = update.SetRemoteTotal(val)
			}
		case "LocalTotal":
			if val, ok := value.(int64); ok {
				update = update.SetLocalTotal(val)
			}
		case "CreatedCount":
			if val, ok := value.(int64); ok {
				update = update.SetCreatedCount(val)
			}
		case "UpdatedCount":
			if val, ok := value.(int64); ok {
				update = update.SetUpdatedCount(val)
			}
		case "DeletedCount":
			if val, ok := value.(int64); ok {
				update = update.SetDeletedCount(val)
			}
		case "FailedCount":
			if val, ok := value.(int64); ok {
				update = update.SetFailedCount(val)
			}
		case "UpdatedAt":
			if val, ok := value.(time.Time); ok {
				update = update.SetUpdatedAt(val)
			}
		case "LastSuccessAt":
			if val, ok := value.(time.Time); ok {
				update = update.SetLastSuccessAt(val)
			}
		case "LastSyncAt":
			if val, ok := value.(time.Time); ok {
				update = update.SetLastSyncAt(val)
			}
		case "LastErrorMessage":
			if val, ok := value.(string); ok {
				update = update.SetLastErrorMessage(val)
			}
		}
	}
	return update.Save(ctx)
}
