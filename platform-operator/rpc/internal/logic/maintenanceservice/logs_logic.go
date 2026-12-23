package maintenanceservicelogic

import (
	"context"
	"encoding/json"
	"math"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-operator/rpc/ent"
	"oa.98ent.com/p9/platform-operator/rpc/ent/maintenancelog"
	"oa.98ent.com/p9/platform-operator/rpc/internal/svc"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
)

type LogsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewLogsLogic 关联当前操作日志查询。
func NewLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogsLogic {
	return &LogsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Logs 按目标分站过滤操作日志，分页按保存时间和ID倒序，不执行下发或修复数据。
func (l *LogsLogic) Logs(in *message.MaintenanceLogsRequest) (*message.MaintenanceLogsResponse, error) {
	if err := maintenanceIdentity(l.ctx); err != nil {
		return nil, err
	}
	page, size := max(in.GetPage(), 1), in.GetPageSize() // 页码至少1，每页默认20、最多100。
	if size <= 0 {
		size = 20
	}
	size = min(size, 100)
	if page > math.MaxInt32/size || in.GetOperatorId() < 0 {
		return nil, status.Error(codes.InvalidArgument, "分页或分站ID无效")
	}
	query := l.svcCtx.DB.MaintenanceLog.Query()
	// 一条日志可能包含多个分站，按targets中的分站ID筛选整条操作。
	if in.GetOperatorId() > 0 {
		query = query.Where(func(selector *sql.Selector) {
			// 固定JSONB表达式使用绑定参数，不拼接用户输入。
			selector.Where(sql.P(func(builder *sql.Builder) {
				builder.WriteString("EXISTS (SELECT 1 FROM jsonb_array_elements(").
					Ident(selector.C(maintenancelog.FieldTargets)).
					WriteString(") AS target WHERE (target->>'operator_id')::bigint = ").
					Arg(in.OperatorId).
					WriteByte(')')
			}))
		})
	}
	total, err := query.Clone().Count(l.ctx) // 先统计同一筛选条件的总数，后面再取当前页。
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	rows, err := query.
		Order(ent.Desc(maintenancelog.FieldCreatedAt), ent.Desc(maintenancelog.FieldID)).
		Offset(int((page - 1) * size)).
		Limit(int(size)).
		All(l.ctx)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	result := &message.MaintenanceLogsResponse{
		List:  make([]*message.MaintenanceLogInfo, 0, len(rows)), // 无记录仍返回空数组。
		Total: int64(total),                                      // 当前筛选条件下的操作记录总数。
	}
	for _, row := range rows {
		item := &message.MaintenanceLogInfo{
			Id:        row.ID,                    // 维护操作记录ID。
			RequestNo: row.RequestNo,             // 管理员提交的原始请求编号。
			Action:    row.Action,                // 当时执行的维护操作。
			SenderId:  row.SenderID,              // 发起操作的总站管理员ID。
			CreatedAt: row.CreatedAt.UnixMilli(), // 首次保存操作的Unix毫秒时间。
		}
		if err = json.Unmarshal(row.Results, &item.Results); err != nil { // 还原当时保存的版本和指令编号，不查询或执行新计划。
			return nil, maintenanceError(l.Logger, err)
		}
		if len(row.Messages) > 0 {
			if err = json.Unmarshal(row.Messages, &item.Messages); err != nil {
				return nil, maintenanceError(l.Logger, err)
			}
		}
		result.List = append(result.List, item)
	}
	return result, nil
}
