package operator

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-base/rpc/ent"
	"oa.98ent.com/p9/operator-base/rpc/ent/maintenanceevent"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// MaintenanceDetail 公开查询本分站事件，只返回文案和时间，不返回管理员及Salt处理字段。
func (d *Service) MaintenanceDetail(ctx context.Context, in *maintenance.MaintenanceDetailReq) (*maintenance.MaintenanceDetailResp, error) {
	if !maintenanceCode.MatchString(in.GetOperatorCode()) || in.GetEventId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "分站编码或维护事件ID无效")
	}
	// ID与分站同时限定，不能用其他分站的事件编号读取历史文案。
	row, err := d.db.MaintenanceEvent.Query().
		Where(maintenanceevent.IDEQ(in.EventId), maintenanceevent.OperatorCodeEQ(in.OperatorCode)).
		Select(maintenanceevent.FieldID, maintenanceevent.FieldRevision, maintenanceevent.FieldKind,
			maintenanceevent.FieldStartsAt, maintenanceevent.FieldEndsAt, maintenanceevent.FieldMessages).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, status.Error(codes.NotFound, "维护事件不存在")
	}
	if err != nil {
		return nil, err
	}
	messages, err := readMaintenanceMessages(row.Messages)
	if err != nil {
		return nil, err
	}
	return &maintenance.MaintenanceDetailResp{
		EventId:  row.ID,                   // 与WS中的event_id对应。
		Revision: row.Revision,             // 历史版本不能代替当前维护状态。
		Kind:     row.Kind,                 // 当前查询的维护事件类型。
		StartsAt: row.StartsAt.UnixMilli(), // 当时的计划开始，Unix毫秒。
		EndsAt:   row.EndsAt.UnixMilli(),   // 当时的预计结束或实际开放，Unix毫秒。
		Messages: messages,                 // 保存时的语言快照，不读取当前文案覆盖历史。
	}, nil
}
