package manage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/taskpb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
)

type ListTaskConfigLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListTaskConfigLogic 任务配置列表
func NewListTaskConfigLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListTaskConfigLogic {
	return &ListTaskConfigLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListTaskConfigLogic) ListTaskConfig(req *types.ListTaskConfigReq) (resp *types.ListTaskConfigResp, err error) {
	// 获取操作员信息
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	operatorCode := claims.OperatorCode

	// 构建 RPC 请求
	rpcReq := &taskpb.ListTaskConfigReq{
		OperatorCode: operatorCode,
		Category:     req.Category,
		Status:       req.Status,
		Page:         &req.Page,
		PageSize:     &req.PageSize,
	}

	// 调用 RPC
	rpcResp, err := l.svcCtx.TaskServiceRpc.TaskConfigList(l.ctx, rpcReq)
	if err != nil {
		return nil, err
	}
	taskClaimStatsResp, err := l.svcCtx.TaskServiceRpc.GetTaskClaimStats(l.ctx, &taskpb.GetTaskClaimStatsReq{
		OperatorCode: operatorCode,
		TaskCodeList: func() []string {
			codes := make([]string, 0, len(rpcResp.GetList()))
			for _, item := range rpcResp.GetList() {
				codes = append(codes, item.TaskCode)
			}
			return codes
		}(),
	})
	if err != nil {
		return nil, err
	}
	taskGlobalConfigResp, err := l.svcCtx.TaskServiceRpc.TaskGlobalConfigList(l.ctx, &taskpb.ListTaskGlobalConfigReq{
		OperatorCode: operatorCode,
	})
	if err != nil {
		l.Errorf("failed to list task global config: %v", err)
		return nil, err
	}
	// 获取taskGlobalConfigResp.GetList()列表中激活的全局任务配置
	var activeTaskGlobalConfig *taskpb.TaskGlobalConfig
	for _, config := range taskGlobalConfigResp.GetList() {
		if config.Active {
			activeTaskGlobalConfig = config
		}
	}
	if activeTaskGlobalConfig == nil {
		l.Errorf("no active task global config found")
		return nil, fmt.Errorf("no active task global config found")
	}

	lang := i18n.Lang(l.ctx, nil)
	logx.Infof("ListTaskConfig lang: %s", lang)

	// 转换响应
	list := make([]types.TaskConfig, 0, len(rpcResp.GetList()))
	for _, item := range rpcResp.GetList() {
		namei18nObj := make(map[string]string)
		_ = json.Unmarshal([]byte(item.NameI18N), &namei18nObj)
		descriptioni18nObj := make(map[string]string)
		_ = json.Unmarshal([]byte(item.DescriptionI18N), &descriptioni18nObj)

		name := namei18nObj[lang]
		description := descriptioni18nObj[lang]
		claimedCount := int64(0)
		claimedAmount := int64(0)
		for _, stat := range taskClaimStatsResp.GetList() {
			if stat.TaskCode == item.TaskCode {
				claimedCount = stat.ClaimedCount
				claimedAmount = stat.ClaimedAmount
				break
			}
		}
		status := item.Status
		// 如果全局任务配置未激活，则将状态设置为 2（禁用）
		if !activeTaskGlobalConfig.GetStatus() {
			status = 2
		}
		list = append(list, types.TaskConfig{
			Id:                  item.Id,
			OperatorCode:        item.OperatorCode,
			TaskCode:            item.TaskCode,
			Category:            item.Category,
			Name:                name,
			NameI18n:            item.NameI18N,
			Description:         description,
			DescriptionI18n:     item.DescriptionI18N,
			Status:              status,
			EnabledStatusButton: activeTaskGlobalConfig.GetStatus(),
			CompletionAmount:    item.CompletionAmount,
			RewardAmount:        item.RewardAmount,
			ClaimedCount:        claimedCount,
			ClaimedAmount:       claimedAmount,
			PayoutMode:          item.PayoutMode,
			Sort:                item.Sort,
			UserCode:            item.UserCode,
			UserName:            item.UserName,
			CreatedAt:           item.CreatedAt,
			UpdatedAt:           item.UpdatedAt,
		})
	}

	return &types.ListTaskConfigResp{
		Total:    rpcResp.GetTotal(),
		List:     list,
		Page:     rpcResp.GetPage(),
		PageSize: rpcResp.GetPageSize(),
	}, nil
}
