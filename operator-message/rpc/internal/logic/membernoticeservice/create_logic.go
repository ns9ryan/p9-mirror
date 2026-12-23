package membernoticeservicelogic

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-message/pkg/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
	origin *memberNoticeOrigin // 自动事件保存时提供业务来源，不构造或冒用管理员Claims。
}

// NewCreateLogic 构造通知保存逻辑，事务由 saveCreate 开启。
func NewCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateLogic {
	return &CreateLogic{
		ctx:    ctx,                   // 保留创建请求身份和取消信号。
		svcCtx: svcCtx,                // 复用消息数据库及本实例发送信号。
		Logger: logx.WithContext(ctx), // 关联本次通知保存日志。
	}
}

// 同一事务保存正文和全部接收会员，失败全部回滚；本方法不等待后台发送提醒。
func (l *CreateLogic) Create(in *membernoticepb.CreateMemberNoticeRequest) (result *membernoticepb.CreateMemberNoticeResponse, err error) {
	// 照CRM在RPC业务入口只上报一次；正文保存成功不代表WS、MQTT或接收人已确认。
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.notice.create", &err, func(businessErr error) audit.Operation {
		return createNoticeAudit(in, result, businessErr)
	})()
	defer func() {
		if err == nil && result != nil {
			l.svcCtx.WakeMemberNotices() // 新建或幂等成功只唤醒本实例，不重置投递次数。
		}
	}()
	request, hash, err := createInput(l.ctx, in) // RPC只校验本服务输入和内部管理员身份。
	if err != nil {
		return nil, err
	}
	result, err = existingCreate(l.ctx, l.svcCtx.DB, request, hash) // 先返回原结果，重试不创建新通知。
	if err != nil || result != nil {
		return result, createError(l.Logger, err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond) // 正文和所有收件关系共用毫秒创建时间。
	if err = membernotice.ValidateTime(request, now); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	result, err = l.saveCreate(request, hash, now) // 实际开启并提交同一个数据库事务，不发送网络消息。
	if err == nil {
		return result, nil
	}
	if ent.IsConstraintError(err) {
		// 并发编号冲突时，保存事务已回滚；重新查询原结果并比较摘要。
		result, lookupErr := existingCreate(l.ctx, l.svcCtx.DB, request, hash)
		if lookupErr != nil || result != nil {
			return result, createError(l.Logger, lookupErr)
		}
	}
	return nil, createError(l.Logger, err)
}

// createNoticeAudit 只记录已提交通知编号、接收数量和调度时间，不复制正文或会员名单。
func createNoticeAudit(in *membernoticepb.CreateMemberNoticeRequest, result *membernoticepb.CreateMemberNoticeResponse, businessErr error) audit.Operation {
	if businessErr != nil || result.GetMessageId() <= 0 {
		return audit.Operation{} // 保存失败或结果未知时，不把请求内容伪装成已保存快照。
	}
	operation := audit.Resource("member_notice", result.GetMessageId())
	changed := 1
	if result.GetIsDuplicate() {
		changed = 0 // 网络重试取得原结果，不算再次创建通知。
	}
	operation.After = map[string]any{
		"noticeId":      result.GetMessageId(),     // 本服务已提交的通知ID。
		"requestNo":     in.GetRequestNo(),         // 原操作编号，便于关联网络重试。
		"receiverCount": result.GetReceiverCount(), // 原接收范围数量，不代表已发送或已读。
		"scheduledAt":   in.GetScheduledAt(),       // Unix毫秒，0表示立即。
		"expiresAt":     in.GetExpiresAt(),         // Unix毫秒，0表示不过期。
		"isDuplicate":   result.GetIsDuplicate(),   // 是否返回首次创建结果。
		"affectedCount": changed,                   // 本次新建数，幂等重试为0。
	}
	return operation
}
