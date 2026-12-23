package maintenanceservicelogic

import (
	"context"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/platform-operator/rpc/ent"
)

// maintenanceExpired 总站查询与下发共用截止时间，手动计划必须显式开放。
func maintenanceExpired(row *ent.OperatorMaintenance, now time.Time) bool {
	return row.AutoOpen && row.EndsAt != nil && !now.Before(*row.EndsAt)
}

// maintenanceIdentity 只接受API经Core核实的总站管理员，不接受前端自报身份。
func maintenanceIdentity(ctx context.Context) error {
	claims := ctxdata.ClaimsFromCtx(ctx)
	if claims == nil || claims.UserID <= 0 {
		return status.Error(codes.Unauthenticated, "请先登录总站")
	}
	types := metadata.ValueFromIncomingContext(ctx, "x-user-type") // API在Core认证后传入总站类型。
	if !claims.IsPlatform || string(claims.TokenType) != "access" || len(types) != 1 || types[0] != "platform" {
		return status.Error(codes.PermissionDenied, "仅总站管理员可设置维护")
	}
	return nil
}

// maintenanceError 未知数据库错误仅记录后端日志，保留冲突、取消及认证错误。
func maintenanceError(logger logx.Logger, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	if status.Code(err) != codes.Unknown {
		return err
	}
	logger.Errorw("处理分站后台维护失败", logx.Field("error", err))
	return status.Error(codes.Internal, "维护操作暂时无法处理，请稍后重试")
}
