package maintenanceservicelogic

import (
	"context"
	"encoding/json"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	notice "oa.98ent.com/p9/platform-operator/pkg/maintenance"
	"oa.98ent.com/p9/platform-operator/rpc/ent"
	"oa.98ent.com/p9/platform-operator/rpc/ent/maintenancedelivery"
	"oa.98ent.com/p9/platform-operator/rpc/ent/operatormaintenance"
	"oa.98ent.com/p9/platform-operator/rpc/internal/svc"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
)

type LookupLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewLookupLogic 构造本站计划只读查询。
func NewLookupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LookupLogic {
	return &LookupLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Lookup 只查询当前页计划及最新指令下发状态，时间状态为总站计划推算，不冒充分站执行回执。
func (l *LookupLogic) Lookup(in *message.MaintenanceLookupRequest) (*message.MaintenanceLookupResponse, error) {
	if err := maintenanceIdentity(l.ctx); err != nil {
		return nil, err
	}
	if len(in.GetOperatorIds()) > 100 {
		return nil, status.Error(codes.InvalidArgument, "每次最多查询100个分站")
	}
	for _, id := range in.GetOperatorIds() {
		if id <= 0 {
			return nil, status.Error(codes.InvalidArgument, "分站ID无效")
		}
	}
	result := &message.MaintenanceLookupResponse{List: make([]*message.MaintenanceState, 0)}
	if len(in.GetOperatorIds()) == 0 {
		return result, nil
	}
	// 只查当前页目标的总站维护计划，没有记录的分站由API补默认显示。
	rows, err := l.svcCtx.DB.OperatorMaintenance.Query().
		Where(operatormaintenance.OperatorIDIn(in.OperatorIds...)).
		All(l.ctx)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.NoticeID)
	}
	// 查询维护投递表最新下发状态；分站保存不等于维护已开始。
	deliveries, err := l.svcCtx.DB.MaintenanceDelivery.Query().
		Where(maintenancedelivery.IDIn(ids...)).
		All(l.ctx)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	byID := make(map[int64]*ent.MaintenanceDelivery, len(deliveries))
	for _, row := range deliveries {
		byID[row.ID] = row
	}
	now := time.Now().UTC() // 当前UTC仅用于计算计划展示状态，不写数据库。
	for _, row := range rows {
		item := maintenanceState(row, now)
		if len(row.Messages) > 0 {
			if err = json.Unmarshal(row.Messages, &item.Messages); err != nil {
				return nil, maintenanceError(l.Logger, err)
			}
		}
		item.DeliveryStatus = maintenanceDeliveryStatus(row, byID[row.NoticeID])
		result.List = append(result.List, item)
	}
	return result, nil
}

// maintenanceState 缺失时段保持0，不补建计划；管理员在线人数由独立真实来源提供。
func maintenanceState(row *ent.OperatorMaintenance, now time.Time) *message.MaintenanceState {
	item := &message.MaintenanceState{
		OperatorId:   row.OperatorID,   // 资料服务的分站ID。
		OperatorCode: row.OperatorCode, // 目标分站编码。
		Revision:     row.Revision,     // 总站当前计划版本。
		NotifyBefore: row.NotifyBefore, // 是否提前提醒管理员。
		AutoOpen:     row.AutoOpen,     // 自动模式在结束时刻开放。
	}
	// 总站不等分站回执才更新展示，保留版本和原投递编号供核对。
	if maintenanceExpired(row, now) {
		item.AutoOpen = false
		item.NotifyBefore = false
		return item
	}
	if row.StartsAt != nil {
		item.StartsAt = row.StartsAt.UnixMilli()
	}
	if row.EndsAt != nil {
		item.EndsAt = row.EndsAt.UnixMilli()
	}
	item.HasPlan = row.StartsAt != nil && row.EndsAt != nil                           // open清除时段后没有有效计划。
	item.ScheduledMaintenance = item.StartsAt > 0 && now.UnixMilli() >= item.StartsAt // 自动到期的计划已在上方排除。
	return item
}

// maintenanceDeliveryStatus 同时核对站点及计划版本，避免复用旧通知ID时配上其他指令状态。
func maintenanceDeliveryStatus(row *ent.OperatorMaintenance, delivery *ent.MaintenanceDelivery) int64 {
	if delivery == nil || delivery.OperatorID != row.OperatorID || delivery.OperatorCode != row.OperatorCode {
		return -1 // 无匹配指令代表未知，不当成保存或执行成功。
	}
	var command notice.OperatorMaintenanceCommand
	if json.Unmarshal(delivery.Payload, &command) != nil || command.Revision != row.Revision {
		return -1
	}
	return delivery.Status
}
