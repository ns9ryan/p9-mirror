package taskservicelogic

import (
	"context"
	"encoding/json"
	"oa.98ent.com/p9/common/audit"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/taskglobalconfig"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/taskpb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateTaskGlobalConfigLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateTaskGlobalConfigLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateTaskGlobalConfigLogic {
	return &UpdateTaskGlobalConfigLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: task_global_config 更新任务全局配置
func (l *UpdateTaskGlobalConfigLogic) UpdateTaskGlobalConfig(in *taskpb.UpdateTaskGlobalConfigReq) (resp *taskpb.UpdateTaskGlobalConfigResp, err error) {
	var snapshots audit.Snapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "task.global-config.update", &err, func(result error) audit.Operation {
		return snapshots.Operation(audit.TargetTaskGlobalConfig, result)
	})()

	// 验证操作员权限
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	operatorCode := claims.OperatorCode

	// 获取当前时间（整秒）
	nowSeconds := time.Now().Unix()
	l.Infof("current time (seconds): %d", nowSeconds)

	// 获取当前的全局配置
	config, err := l.svcCtx.DB.TaskGlobalConfig.Query().
		Where(
			taskglobalconfig.OperatorCodeEQ(operatorCode),
		).
		Only(l.ctx)
	if err != nil {
		l.Errorf("failed to query task global config: %v", err)
		return nil, xerr.RpcErr(err)
	} else {
		snapshots.TargetID = operatorCode
		snapshots.Before = taskGlobalConfigSnapshot(config)
		// 更新现有配置
		config, err = l.updateTaskGlobalConfig(config, in, operatorCode, nowSeconds)
		if err != nil {
			l.Errorf("failed to update task global config: %v", err)
			return nil, xerr.RpcErr(err)
		}
	}

	snapshots.After = taskGlobalConfigSnapshot(config)

	// 转换为 proto 消息返回
	return &taskpb.UpdateTaskGlobalConfigResp{
		TaskGlobalConfig: convertTaskGlobalConfigToProto(config),
	}, nil
}

// updateTaskGlobalConfig 更新现有全局配置
func (l *UpdateTaskGlobalConfigLogic) updateTaskGlobalConfig(config *ent.TaskGlobalConfig, in *taskpb.UpdateTaskGlobalConfigReq, operatorCode string, nowSeconds int64) (*ent.TaskGlobalConfig, error) {
	updateBuilder := l.svcCtx.DB.TaskGlobalConfig.UpdateOne(config)

	// 判断是否需要延迟生效
	if in.EffectTime != nil && *in.EffectTime > 0 {
		effectTimeSeconds := *in.EffectTime / 1000 // 毫秒转整秒
		if effectTimeSeconds > nowSeconds {
			// 生效时间 > 当前时间
			l.Infof("生效时间在未来，设置为待生效: effect_time=%d, now=%d", effectTimeSeconds, nowSeconds)

			// 只更新 effect_time 字段
			updateBuilder = updateBuilder.SetEffectTime(time.UnixMilli(*in.EffectTime))

			// 执行更新
			updated, err := updateBuilder.Save(l.ctx)
			if err != nil {
				return nil, err
			}

			// 调用 SetPendingTaskGlobalConfig 保存待生效配置
			pendingConfig := l.buildPendingConfig(in, operatorCode)
			if err := l.svcCtx.RedisQueue.SetPendingTaskGlobalConfig(l.ctx, operatorCode, pendingConfig); err != nil {
				l.Errorf("⚠️ [待生效配置设置失败] 保存待生效配置失败: operatorCode=%s, err=%v", operatorCode, err)
				// 不影响业务流程，仅记录日志
			} else {
				l.Infof("✓ [待生效配置设置成功] 待生效配置已保存到 Redis: operatorCode=%s", operatorCode)
			}

			return updated, nil
		}
	}
	l.Infof("生效时间 <= 当前时间 或 未设置，直接更新所有字段")
	// 生效时间 <= 当前时间 或 未设置，正常更新所有字段
	if in.AutoLevelIds != nil {
		var ids []int64
		if err := json.Unmarshal(in.AutoLevelIds, &ids); err == nil {
			updateBuilder = updateBuilder.SetAutoLevelIds(ids)
		}
	}
	if in.FixedLevelIds != nil {
		var ids []int64
		if err := json.Unmarshal(in.FixedLevelIds, &ids); err == nil {
			updateBuilder = updateBuilder.SetFixedLevelIds(ids)
		}
	}
	if in.TurnoverMultiple != nil {
		updateBuilder = updateBuilder.SetTurnoverMultiple(int(*in.TurnoverMultiple))
	}
	if in.ClientTypes != nil {
		var clientTypes []int64
		if err := json.Unmarshal(in.ClientTypes, &clientTypes); err == nil {
			updateBuilder = updateBuilder.SetClientTypes(clientTypes)
		}
	}
	if in.LimitDevice != nil {
		updateBuilder = updateBuilder.SetLimitDevice(*in.LimitDevice)
	}
	if in.Status != nil {
		updateBuilder = updateBuilder.SetStatus(*in.Status)
	}
	if in.EffectTime != nil && *in.EffectTime > 0 {
		updateBuilder = updateBuilder.SetEffectTime(time.UnixMilli(*in.EffectTime))
	}

	// 执行更新
	updated, err := updateBuilder.Save(l.ctx)
	if err != nil {
		return nil, err
	}
	// 清除 Redis 中的全局任务配置缓存，以便下次查询时重新加载最新配置
	if err := l.svcCtx.RedisQueue.InvalidateTaskGlobalConfigCache(l.ctx, operatorCode); err != nil {
		l.Errorf("⚠️ [缓存清理失败] 清除全局任务配置缓存失败: operatorCode=%s, err=%v", operatorCode, err)
	}

	l.Infof("✓ [配置更新成功] 任务全局配置已更新: operatorCode=%s", operatorCode)
	return updated, nil
}

// buildPendingConfig 构建待生效的配置对象（用于保存到 Redis）
func (l *UpdateTaskGlobalConfigLogic) buildPendingConfig(in *taskpb.UpdateTaskGlobalConfigReq, operatorCode string) *ent.TaskGlobalConfig {
	config := &ent.TaskGlobalConfig{
		OperatorCode: operatorCode,
	}

	if in.AutoLevelIds != nil {
		var ids []int64
		json.Unmarshal(in.AutoLevelIds, &ids)
		config.AutoLevelIds = ids
	}
	if in.FixedLevelIds != nil {
		var ids []int64
		json.Unmarshal(in.FixedLevelIds, &ids)
		config.FixedLevelIds = ids
	}
	if in.TurnoverMultiple != nil {
		config.TurnoverMultiple = int(*in.TurnoverMultiple)
	}
	if in.ClientTypes != nil {
		var clientTypes []int64
		json.Unmarshal(in.ClientTypes, &clientTypes)
		config.ClientTypes = clientTypes
	}
	if in.LimitDevice != nil {
		config.LimitDevice = *in.LimitDevice
	}
	if in.Status != nil {
		config.Status = *in.Status
	}
	if in.EffectTime != nil {
		config.EffectTime = func() *time.Time {
			t := time.UnixMilli(*in.EffectTime)
			return &t
		}()
	}

	return config
}

// convertTaskGlobalConfigToProto 将 ent.TaskGlobalConfig 转换为 proto 消息
func convertTaskGlobalConfigToProto(config *ent.TaskGlobalConfig) *taskpb.TaskGlobalConfig {
	return &taskpb.TaskGlobalConfig{
		Id:               config.ID,
		OperatorCode:     config.OperatorCode,
		AutoLevelIds:     config.AutoLevelIds,
		FixedLevelIds:    config.FixedLevelIds,
		TurnoverMultiple: int32(config.TurnoverMultiple),
		ClientTypes:      config.ClientTypes,
		LimitDevice:      config.LimitDevice,
		EffectTime: func() int64 {
			if config.EffectTime == nil {
				return 0
			}
			return config.EffectTime.UnixMilli()
		}(),
		Status:    config.Status,
		Timezone:  config.Timezone,
		CreatedAt: config.CreatedAt.UnixMilli(),
		UpdatedAt: config.UpdatedAt.UnixMilli(),
	}
}
