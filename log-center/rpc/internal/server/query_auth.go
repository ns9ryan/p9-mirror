// 本文件负责审计查询 RPC 开关拦截。
package server

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

// QueryAccess 按查询开关控制对应 RPC 的可用性。
func QueryAccess(enabled bool) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		switch info.FullMethod {
		case pb.LogCenter_ListEvents_FullMethodName, pb.LogCenter_SummarizeEvents_FullMethodName, pb.LogCenter_GetEvent_FullMethodName:
		default:
			return next(ctx, req)
		}
		if !enabled {
			return nil, status.Error(codes.Unavailable, "audit query unavailable")
		}
		// Core API authenticates the user and supplies the query scope over the internal network.
		return next(ctx, req)
	}
}
