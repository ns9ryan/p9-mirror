package taskservicelogic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/modules/cache"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/membertaskreward"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/taskpb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
)

type GetTaskClaimStatsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetTaskClaimStatsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetTaskClaimStatsLogic {
	return &GetTaskClaimStatsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// CountDistinct 创建一个COUNT(DISTINCT field)聚合函数
func CountDistinct(field string) ent.AggregateFunc {
	return func(s *sql.Selector) string {
		return sql.Count("DISTINCT " + s.C(field))
	}
}

// get_task_claim_stats 获取任务领取统计（已领取人数、已领取金额）
func (l *GetTaskClaimStatsLogic) GetTaskClaimStats(in *taskpb.GetTaskClaimStatsReq) (*taskpb.GetTaskClaimStatsResp, error) {

	// 验证操作员权限
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	operatorCode := claims.OperatorCode

	// 没有任务编码，直接返回空列表
	if len(in.TaskCodeList) == 0 {
		return &taskpb.GetTaskClaimStatsResp{
			List: []*taskpb.TaskClaimStats{},
		}, nil
	}

	// 任务编码去重
	taskCodeSet := make(map[string]struct{}, len(in.TaskCodeList))
	taskCodes := make([]string, 0, len(in.TaskCodeList))

	for _, code := range in.TaskCodeList {
		if code == "" {
			continue
		}

		if _, exists := taskCodeSet[code]; exists {
			continue
		}

		taskCodeSet[code] = struct{}{}
		taskCodes = append(taskCodes, code)
	}

	if len(taskCodes) == 0 {
		return &taskpb.GetTaskClaimStatsResp{
			List: []*taskpb.TaskClaimStats{},
		}, nil
	}

	// 生成缓存 key
	cacheKey := fmt.Sprintf("task_claim_stats:%s:%s", operatorCode, strings.Join(taskCodes, ","))

	// 使用缓存获取数据，如果缓存不存在则从数据库读取并设置缓存
	cacheData, err := cache.OneSecondsCache.GetC(
		cacheKey,
		func(params map[string]any) (any, error) {
			// 数据库查询回调函数
			return l.queryTaskClaimStatsFromDB(taskCodes, operatorCode)
		},
		nil,
		false,
	)
	if err != nil {
		l.Errorf("failed to get task claim stats, operator: %s, err: %v",
			operatorCode, err)
		return nil, xerr.RpcErr(err)
	}

	// 将缓存数据转换为响应格式
	statsJSON, _ := json.Marshal(cacheData)
	var stats []map[string]interface{}
	_ = json.Unmarshal(statsJSON, &stats)

	// 构建响应
	resp := &taskpb.GetTaskClaimStatsResp{
		List: make([]*taskpb.TaskClaimStats, 0, len(taskCodes)),
	}

	// 构建查询结果 Map
	resultMap := make(map[string]map[string]interface{})
	for _, stat := range stats {
		if taskCode, ok := stat["task_code"].(string); ok {
			resultMap[taskCode] = stat
		}
	}

	// 按请求顺序返回结果，没有数据的任务返回 0
	for _, taskCode := range taskCodes {
		if stat, exists := resultMap[taskCode]; exists {
			claimedCount := int64(0)
			claimedAmount := int64(0)

			if count, ok := stat["claimed_count"].(float64); ok {
				claimedCount = int64(count)
			}
			if amount, ok := stat["claimed_amount"].(float64); ok {
				claimedAmount = int64(amount)
			}

			resp.List = append(resp.List, &taskpb.TaskClaimStats{
				TaskCode:      taskCode,
				ClaimedCount:  claimedCount,
				ClaimedAmount: claimedAmount,
			})
		} else {
			resp.List = append(resp.List, &taskpb.TaskClaimStats{
				TaskCode:      taskCode,
				ClaimedCount:  0,
				ClaimedAmount: 0,
			})
		}
	}

	return resp, nil
}

// queryTaskClaimStatsFromDB 从数据库查询任务领取统计数据
func (l *GetTaskClaimStatsLogic) queryTaskClaimStatsFromDB(taskCodes []string, operatorCode string) (interface{}, error) {
	// 使用数据库聚合查询：按 task_code 分组，统计 COUNT(DISTINCT member_global_id) 和 SUM(amount)
	type TaskStats struct {
		TaskCode      string `json:"task_code"`
		ClaimedCount  int64  `json:"claimed_count"`
		ClaimedAmount int64  `json:"claimed_amount"`
	}

	stats := make([]TaskStats, 0)
	err := l.svcCtx.DB.MemberTaskReward.Query().
		Where(membertaskreward.OperatorCode(operatorCode)).
		Where(membertaskreward.TaskCodeIn(taskCodes...)).
		Where(membertaskreward.Status(99)). // status=99 表示已派发
		GroupBy(membertaskreward.FieldTaskCode).
		Aggregate(
			ent.As(CountDistinct(membertaskreward.FieldMemberGlobalID), "claimed_count"),
			ent.As(ent.Sum(membertaskreward.FieldAmount), "claimed_amount"),
		).
		Scan(l.ctx, &stats)
	if err != nil {
		l.Errorf("failed to query task claim stats from db, operator: %s, err: %v",
			operatorCode, err)
		return nil, err
	}

	return stats, nil
}
