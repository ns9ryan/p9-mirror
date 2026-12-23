package task

import (
	"context"
	"encoding/json"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	pb "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// executeMaintenance 复用原业务任务WS入口，只把计划交本站base保存，不走通知通道。
func (s *Service) executeMaintenance(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	if s.operatorBaseRpc == nil || len(s.MaintenanceSecret) < 32 {
		return nil, status.Error(codes.Unavailable, "维护服务未配置")
	}
	var in pb.ApplyMaintenanceReq
	if err := protojson.Unmarshal(params, &in); err != nil {
		return nil, status.Error(codes.InvalidArgument, "维护指令格式无效")
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 超时仍使用原投递编号重试。
	defer cancel()
	callCtx = metadata.AppendToOutgoingContext(callCtx, "x-maintenance-key", s.MaintenanceSecret)
	result, err := s.operatorBaseRpc.ApplyMaintenance(callCtx, &in)
	if err != nil {
		return nil, err
	}
	select {
	case s.MaintenanceWake <- struct{}{}:
	default:
	} // 提交后才唤醒，到点任务仍在数据库。
	return protojson.Marshal(result)
}
