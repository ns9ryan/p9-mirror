package membernoticeservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckCreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewCheckCreateLogic 构造创建前的幂等查询逻辑，不写入通知或唤醒发送任务。
func NewCheckCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckCreateLogic {
	return &CheckCreateLogic{
		ctx:    ctx,                   // 传递管理员身份和查询期限。
		svcCtx: svcCtx,                // 复用本站消息数据库。
		Logger: logx.WithContext(ctx), // 关联本次幂等查询日志。
	}
}

// 只读核对原请求，内容冲突返回错误，不修改通知或接收关系。
func (l *CheckCreateLogic) CheckCreate(in *membernoticepb.CreateMemberNoticeRequest) (*membernoticepb.CheckMemberNoticeResponse, error) {
	request, hash, err := createInput(l.ctx, in) // 复用创建的身份与参数校验，确保摘要一致。
	if err != nil {
		return nil, err
	}
	// 只查询已提交主记录，未命中不补写，也不校验已经过去的计划时间。
	result, err := existingCreate(l.ctx, l.svcCtx.DB, request, hash)
	if err != nil {
		return nil, createError(l.Logger, err)
	}
	return &membernoticepb.CheckMemberNoticeResponse{
		Found:  result != nil, // 找到原记录时允许API跳过CRM重新核对。
		Result: result,        // 原创建结果或nil。
	}, nil
}
