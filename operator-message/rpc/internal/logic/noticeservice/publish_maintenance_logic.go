package noticeservicelogic

import (
	"context"
	"encoding/json"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/noticepb"
)

type PublishMaintenanceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewPublishMaintenanceLogic 构造维护事件转发，不调用Core或修改会员通知。
func NewPublishMaintenanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PublishMaintenanceLogic {
	return &PublishMaintenanceLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// PublishMaintenance 复用agent服务认证，Redis发布失败明确返回，operator-base待通知事件保持未确认供重试。
func (l *PublishMaintenanceLogic) PublishMaintenance(in *noticepb.MaintenanceEventRequest) (*noticepb.MaintenanceEventResponse, error) {
	// 复用原agent通知接收认证，核实服务密钥后才允许发布。
	if err := NewReceiveLogic(l.ctx, l.svcCtx).authenticate(); err != nil {
		return nil, err
	}
	event := noticeevent.Event{
		Type:         in.GetKind(),         // 维护开始、结束、提前提醒或立即踢线。
		OperatorCode: in.GetOperatorCode(), // 仅交给该分站的后台连接。
		Maintenance: &noticeevent.Maintenance{
			EventID:  in.GetEventId(),  // operator-base保存的事件ID，供重复提醒识别。
			Revision: in.GetRevision(), // 关联计划版本，供前端排除旧版本消息。
			StartsAt: in.GetStartsAt(), // 计划开始Unix毫秒。
			EndsAt:   in.GetEndsAt(),   // 计划结束Unix毫秒。
		},
	}
	// 只允许约定的维护事件，不把任意消息当作后台退出指令。
	if !event.IsMaintenance() || !deliveryPattern.MatchString(event.OperatorCode) {
		return nil, status.Error(codes.InvalidArgument, "维护事件无效")
	}
	if l.svcCtx.Events == nil {
		return nil, status.Error(codes.Unavailable, "维护实时提醒Redis未配置")
	}
	data, err := json.Marshal(event) // 仅传公开维护时间和版本，不含Token或管理员资料。
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "维护事件无法编码")
	}
	// 复用配置了读写超时的Redis客户端；发布成功不代表前端收到，漏收通过维护状态接口补查。
	if err = l.svcCtx.Events.Publish(l.ctx, l.svcCtx.Config.NoticeRedis.Channel, data).Err(); err != nil {
		l.Errorw("发布分站后台维护事件失败", logx.Field("operator_code", event.OperatorCode), logx.Field("error", err))
		return nil, status.Error(codes.Unavailable, "维护提醒暂时无法发布")
	}
	// 仅确认Redis接受发布，agent据此确认operator-base事件，不代表浏览器收到。
	return &noticepb.MaintenanceEventResponse{}, nil
}
