package taskservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/taskglobalconfig"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/taskpb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
	taskdefaultconfig "oa.98ent.com/p9/operator-activity/task/config"
)

type TaskGlobalConfigListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewTaskGlobalConfigListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TaskGlobalConfigListLogic {
	return &TaskGlobalConfigListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: task_global_config 获取任务全局配置
func (l *TaskGlobalConfigListLogic) TaskGlobalConfigList(in *taskpb.ListTaskGlobalConfigReq) (*taskpb.ListTaskGlobalConfigResp, error) {
	// 验证操作员权限
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	operatorCode := claims.OperatorCode

	// 查询任务全局配置
	config, err := l.svcCtx.DB.TaskGlobalConfig.Query().
		Where(
			taskglobalconfig.OperatorCodeEQ(operatorCode),
		).
		Only(l.ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			l.Infof("task global config not found: operator_code=%s", operatorCode)
			// 初始化
			operatorInfoResp, err := l.svcCtx.OperatorBaseRpc.GetOperatorInfo(ctxdata.WithClaims(l.ctx, claims), nil)
			if err != nil {
				l.Errorf("failed to get operator info: %v", err)
			}
			timezone := operatorInfoResp.TimezoneCode
			createdConfig, err := taskdefaultconfig.InitializeTaskGlobalConfig(l.ctx, l.svcCtx.DB, operatorCode, timezone, operatorInfoResp.SettlementCurrencyCode)
			if err != nil {
				l.Errorf("failed to initialize task global config: %v", err)
				return &taskpb.ListTaskGlobalConfigResp{
					List: nil,
				}, nil
			} else {
				l.Infof("task global config initialized: %v", createdConfig)
				config = createdConfig
			}
		} else {
			l.Errorf("failed to query task global config: %v", err)
			return nil, xerr.RpcErr(err)
		}
	}
	// 转换为 proto 消息
	resp := &taskpb.ListTaskGlobalConfigResp{
		List: []*taskpb.TaskGlobalConfig{
			{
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
				Status:       config.Status,
				Timezone:     config.Timezone,
				CurrencyCode: config.CurrencyCode,
				CreatedAt:    config.CreatedAt.UnixMilli(),
				UpdatedAt:    config.UpdatedAt.UnixMilli(),
				Active:       true,
			},
		},
	}
	pendingData, err := l.svcCtx.RedisQueue.GetPendingTaskGlobalConfig(l.ctx, operatorCode)
	if err != nil {
		l.Infof("failed to get pending task global config: %v", err)
	} else {
		l.Infof("pending task global config retrieved: %v", pendingData)
		resp.List = append(resp.List, &taskpb.TaskGlobalConfig{
			Id:               pendingData.ID,
			OperatorCode:     pendingData.OperatorCode,
			AutoLevelIds:     pendingData.AutoLevelIds,
			FixedLevelIds:    pendingData.FixedLevelIds,
			TurnoverMultiple: int32(pendingData.TurnoverMultiple),
			ClientTypes:      pendingData.ClientTypes,
			LimitDevice:      pendingData.LimitDevice,
			EffectTime: func() int64 {
				if pendingData.EffectTime == nil {
					return 0
				}
				return pendingData.EffectTime.UnixMilli()
			}(),
			Status:       pendingData.Status,
			Timezone:     pendingData.Timezone,
			CurrencyCode: pendingData.CurrencyCode,
			CreatedAt:    pendingData.CreatedAt.UnixMilli(),
			UpdatedAt:    pendingData.UpdatedAt.UnixMilli(),
			Active:       false,
		})
	}

	l.Infof("task global config retrieved successfully: operator_code=%s", operatorCode)
	return resp, nil
}
