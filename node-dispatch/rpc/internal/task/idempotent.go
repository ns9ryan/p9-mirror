package task

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/dispatchtask"
)

// checkIdempotent 检查任务提交幂等性
func (s *Service) checkIdempotent(ctx context.Context, req SubmitRequest) (*ent.DispatchTask, bool, error) {
	// 根据请求编号查询已有任务及执行节点
	taskData, err := s.db.DispatchTask.
		Query().
		Where(dispatchtask.RequestNoEQ(req.RequestNo)).
		WithNode().
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, false, nil
		}

		return nil, false, fmt.Errorf("查询幂等任务失败: %w", err)
	}

	// 获取执行节点
	nodeData, err := taskData.Edges.NodeOrErr()
	if err != nil {
		return nil, false, fmt.Errorf("获取幂等任务执行节点失败: %w", err)
	}

	// 比较任务参数
	sameParams, err := equalJSON(taskData.Params, req.Params)
	// 只兼容维护升级前未保存文案的任务；其他任务继续使用原来的严格JSON比较。
	if taskData.Target == "operator-base" && req.Target == "operator-base" &&
		taskData.TaskType == "APPLY_OPERATOR_MAINTENANCE" && req.TaskType == taskData.TaskType {
		sameParams, err = equalMaintenanceJSON(taskData.Params, req.Params)
	}
	if err != nil {
		return nil, false, fmt.Errorf("比较任务参数失败: %w", err)
	}

	// 相同请求编号必须保持请求内容一致
	if taskData.Target != req.Target ||
		taskData.TaskType != req.TaskType ||
		nodeData.Code != req.NodeCode ||
		!sameParams {
		return nil, false, status.Error(codes.AlreadyExists, "request_no already exists with different content")
	}

	return taskData, true, nil
}

// equalJSON 比较JSON内容是否一致
func equalJSON(left, right json.RawMessage) (bool, error) {
	leftValue, err := decodeJSON(left)
	if err != nil {
		return false, err
	}

	rightValue, err := decodeJSON(right)
	if err != nil {
		return false, err
	}

	return reflect.DeepEqual(leftValue, rightValue), nil
}

// decodeJSON 解析JSON并保留数字精度
func decodeJSON(data json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}

	return value, nil
}

// MaintenanceTaskStatus 复用原任务内容校验，JSONB改变排版不算变更；不查询其他业务任务。
func (s *Service) MaintenanceTaskStatus(ctx context.Context, req SubmitRequest) (*ent.DispatchTask, error) {
	if req.Target != "operator-base" || req.TaskType != "APPLY_OPERATOR_MAINTENANCE" {
		return nil, status.Error(codes.PermissionDenied, "只允许查询维护任务")
	}
	row, exists, err := s.checkIdempotent(ctx, req)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, status.Error(codes.NotFound, "维护任务尚未保存")
	}
	return row, nil
}

// equalMaintenanceJSON 将旧指令缺少的messages与null、空数组视为相同；非空文案仍须逐项一致。
func equalMaintenanceJSON(left, right json.RawMessage) (bool, error) {
	values := make([]any, 0, 2)
	for _, data := range []json.RawMessage{left, right} {
		value, err := decodeJSON(data) // 沿用原解码方式，避免大整数转成浮点数丢失精度。
		if err != nil {
			return false, err
		}
		if object, ok := value.(map[string]any); ok {
			messages := object["messages"]
			items, isArray := messages.([]any)
			if messages == nil || isArray && len(items) == 0 {
				delete(object, "messages") // 只统一没有文案的表示，不忽略未知字段或真实正文变化。
			}
		}
		values = append(values, value)
	}
	return reflect.DeepEqual(values[0], values[1]), nil
}
