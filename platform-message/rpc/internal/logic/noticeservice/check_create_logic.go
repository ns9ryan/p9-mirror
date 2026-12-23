package noticeservicelogic

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-message/rpc/internal/svc"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckCreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCheckCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckCreateLogic {
	return &CheckCreateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 创建前检查幂等结果，重试不重新查询或改变接收分站列表。
func (l *CheckCreateLogic) CheckCreate(in *message.CreateNoticeRequest) (*message.CheckCreateResponse, error) {
	// 复用创建入口的身份和内容校验，确保查询摘要与正式保存使用相同规则。
	req, hash, err := createInput(l.ctx, in)
	if err != nil {
		return nil, err
	}
	// 只读查询原通知及接收范围；未命中返回Found=false，不开启事务或补写数据。
	result, err := existingCreate(l.ctx, l.svcCtx.DB, req, hash)
	if err != nil {
		if status.Code(err) == codes.AlreadyExists {
			return nil, err
		}
		l.Errorf("查询通知创建结果失败: %v", err)
		return nil, status.Error(codes.Internal, "查询通知失败")
	}
	return &message.CheckCreateResponse{
		Found:  result != nil, // 是否已有创建结果。
		Result: result,        // 已存在时返回原结果。
	}, nil
}
