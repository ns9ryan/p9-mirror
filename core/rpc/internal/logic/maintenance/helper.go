package maintenance

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// maintenanceError 保留已定义业务错误，未知数据库细节只在服务端记录。
func maintenanceError(logger logx.Logger, err error) error {
	// 请求取消或超时时，返回对应gRPC状态，避免被误报为数据库内部错误。
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	// 已有认证、权限或参数等明确错误，保留原状态供调用方处理。
	if status.Code(err) != codes.Unknown {
		return err
	}
	// 未分类内部错误仅在服务端记录，对外隐藏SQL和连接信息。
	logger.Errorw("处理分站后台维护失败", logx.Field("error", err))
	return status.Error(codes.Internal, "分站维护暂时无法处理，请稍后重试")
}
