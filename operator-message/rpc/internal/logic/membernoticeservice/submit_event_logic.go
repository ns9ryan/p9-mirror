package membernoticeservicelogic

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/pkg/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	entnotice "oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/config"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"

	"github.com/zeromicro/go-zero/core/logx"
)

type SubmitEventLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewSubmitEventLogic 仅关联当前调用日志，不校验凭据或创建任何数据库记录。
func NewSubmitEventLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SubmitEventLogic {
	return &SubmitEventLogic{
		ctx:    ctx,                   // 来自RPC的请求取消和独立业务凭据。
		svcCtx: svcCtx,                // 复用消息库及来源授权配置，不调用其他服务。
		Logger: logx.WithContext(ctx), // 当前业务调用的关联日志。
	}
}

// SubmitEvent 先核对来源权限，再按原事件去重；同一事务保存正文与待发送关系，不等待MQTT。
func (l *SubmitEventLogic) SubmitEvent(in *membernoticepb.SubmitNoticeEventRequest) (result *membernoticepb.SubmitNoticeEventResponse, err error) {
	defer func() {
		if err == nil && result != nil {
			l.svcCtx.WakeMemberNotices()
		} // 新保存或幂等成功后才唤醒，不改变重试状态。
	}()
	if err := l.authenticateEvent(in); err != nil { // 无效凭据或未授权分站不得查询或写入通知。
		return nil, err
	}
	request, hash, err := eventInput(in) // 只校验本事件需要的参数，摘要不依赖模板文案。
	if err != nil {
		return nil, err
	}
	result, err = l.existingEvent(request, hash) // 已保存重试先返回原结果，不受时间过期或模板更新影响。
	if err != nil || result != nil {
		return result, createError(l.Logger, err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond) // 首次保存及首次发送时间共用UTC毫秒。
	content, err := eventCreateInput(request, now)     // 确认首次提交后才检查发送时间并生成三语言正文。
	if err != nil {
		return nil, err
	}
	writer := NewCreateLogic(l.ctx, l.svcCtx) // 复用本服务事务保存实现，不发RPC、不伪造管理员Claims。
	writer.origin = &memberNoticeOrigin{
		operator:  request.OperatorCode, // 凭据允许的分站。
		senderID:  0,                    // 独立业务来源，没有管理员发送人。
		source:    request.SourceCode,   // 已校验业务来源。
		eventNo:   &request.EventNo,     // 原事件编号，不因重试变化。
		eventType: request.EventType,    // 选择模板的固定编码。
	}
	saved, err := writer.saveCreate(content, hash, now) // 原事务同时提交正文和一条待发送关系。
	if err == nil {
		return &membernoticepb.SubmitNoticeEventResponse{
			MessageId: saved.MessageId, // 已提交通知ID，不代表MQTT已发布。
			SavedAt:   now.UnixMilli(), // 与数据库保存的首次创建时间一致。
			EventNo:   request.EventNo, // 原业务编号，便于对应待发送任务。
		}, nil
	}
	if ent.IsConstraintError(err) {
		// 并发唯一编号冲突时，原保存事务已回滚；重查相同事件而不覆盖正文。
		result, lookupErr := l.existingEvent(request, hash)
		if lookupErr != nil || result != nil {
			return result, createError(l.Logger, lookupErr)
		}
	}
	return nil, createError(l.Logger, err)
}

// authenticateEvent 核对业务凭据及分站授权；事件及参数由后续eventInput按模板统一校验。
// 缺配置或重复配置仅拒绝此方法，不影响服务启动。
func (l *SubmitEventLogic) authenticateEvent(in *membernoticepb.SubmitNoticeEventRequest) error {
	md, _ := metadata.FromIncomingContext(l.ctx)
	secrets := md.Get("x-notice-secret")
	if len(secrets) != 1 || len(secrets[0]) < 32 || len(secrets[0]) > 256 {
		return status.Error(codes.Unauthenticated, "自动通知服务凭据无效")
	}
	var client *config.EventClient
	for index := range l.svcCtx.Config.EventClients {
		candidate := &l.svcCtx.Config.EventClients[index]
		if candidate.SourceCode == in.GetSourceCode() {
			if client != nil {
				return status.Error(codes.Unauthenticated, "自动通知服务凭据无效")
			}
			client = candidate // 按请求来源选择唯一配置，尚未认证成功。
		}
	}
	if client == nil || len(client.Secret) < 32 || len(client.Secret) > 256 {
		return status.Error(codes.Unauthenticated, "自动通知服务凭据无效")
	}
	want := sha256.Sum256([]byte(client.Secret)) // 对配置明文与提交明文分别计算SHA-256，不记录原文或摘要。
	got := sha256.Sum256([]byte(secrets[0]))
	if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
		return status.Error(codes.Unauthenticated, "自动通知服务凭据无效")
	}
	if !slices.Contains(client.OperatorCodes, in.GetOperatorCode()) {
		return status.Error(codes.PermissionDenied, "业务来源未获当前分站授权")
	}
	return nil
}

// eventInput 将Proto字段逐项复制为业务输入，不信任管理员上下文，也不复制Proto内部锁。
func eventInput(in *membernoticepb.SubmitNoticeEventRequest) (*membernotice.EventRequest, string, error) {
	if in == nil || len(in.ProtoReflect().GetUnknown()) != 0 {
		return nil, "", status.Error(codes.InvalidArgument, "通知事件为空或包含不支持的字段")
	}
	params, err := eventParams(in) // oneof只允许一组业务参数，模板再核对必填及多余字段。
	if err != nil {
		return nil, "", err
	}
	request, hash, err := membernotice.PrepareEvent(membernotice.EventRequest{
		SourceCode:   in.SourceCode,   // 已认证来源仍核对格式。
		EventNo:      in.EventNo,      // 同来源同分站的稳定事件编号。
		OperatorCode: in.OperatorCode, // 已获来源授权的分站编码。
		MemberID:     in.MemberId,     // 业务方保证本站会员归属，RPC不跨服务查询CRM。
		EventType:    in.EventType,    // 与参数组及模板一致。
		Params:       params,          // 业务语义参数，不含正文和凭据。
		ScheduledAt:  in.ScheduledAt,  // 计划通知毫秒，0立即。
		ExpiresAt:    in.ExpiresAt,    // 过期毫秒，0不过期。
	})
	if err != nil {
		return nil, "", status.Error(codes.InvalidArgument, err.Error())
	}
	return request, hash, nil
}

// eventParams 只接收模板对应的参数组，未使用字段不要求提交，金额类参数不默认币种。
func eventParams(in *membernoticepb.SubmitNoticeEventRequest) (map[string]string, error) {
	selected := in.ProtoReflect().WhichOneof(in.ProtoReflect().Descriptor().Oneofs().ByName("params"))
	if selected == nil {
		return nil, status.Error(codes.InvalidArgument, "通知事件必须提供对应业务参数")
	}
	value := in.ProtoReflect().Get(selected).Message()
	if !value.IsValid() || len(value.GetUnknown()) != 0 {
		return nil, status.Error(codes.InvalidArgument, "通知业务参数为空或包含不支持的字段")
	}
	params := make(map[string]string)
	switch payload := in.Params.(type) {
	case *membernoticepb.SubmitNoticeEventRequest_Money:
		params["amount"] = payload.Money.Amount     // 金额保留十进制精度。
		params["currency"] = payload.Money.Currency // 金额事件必须明确实际币种。
	case *membernoticepb.SubmitNoticeEventRequest_Reason:
		params["reason"] = payload.Reason.Reason // 拒绝原因事件不需要币种或金额。
	case *membernoticepb.SubmitNoticeEventRequest_Task:
		params["task_name"] = payload.Task.TaskName // 任务显示名保留原文。
		params["amount"] = payload.Task.Amount      // 实际奖励金额。
		params["currency"] = payload.Task.Currency  // 实际奖励币种。
	case *membernoticepb.SubmitNoticeEventRequest_Activity:
		params["activity_name"] = payload.Activity.ActivityName // 活动显示名保留原文。
		params["amount"] = payload.Activity.Amount              // 活动或洗码奖励金额。
		params["currency"] = payload.Activity.Currency          // 对应奖励币种。
		if payload.Activity.SettlementTime != "" {
			params["settlement_time"] = payload.Activity.SettlementTime // 预计结算时间，不等于通知计划发送时间。
		}
		if payload.Activity.AvailableAt != "" {
			params["available_at"] = payload.Activity.AvailableAt // 开放领取时间，带明确时区。
		}
	case *membernoticepb.SubmitNoticeEventRequest_Feedback:
		params["feedback_type"] = payload.Feedback.FeedbackType // 反馈类型显示名。
		params["amount"] = payload.Feedback.Amount              // 已实际到账金额。
		params["currency"] = payload.Feedback.Currency          // 实际币种。
	case *membernoticepb.SubmitNoticeEventRequest_Agent:
		params["agent_account"] = payload.Agent.AgentAccount // 不接收密码或验证码。
	default:
		return nil, status.Error(codes.InvalidArgument, "不支持的通知业务参数组")
	}
	return params, nil // PrepareEvent继续检查本事件的必填及多余字段，错误组不能绕过校验。
}

// existingEvent 按来源分站和编号核对原摘要，包含已删除通知；重试保留原结果，不恢复正文或提醒。
func (l *SubmitEventLogic) existingEvent(request *membernotice.EventRequest, hash string) (*membernoticepb.SubmitNoticeEventResponse, error) {
	row, err := l.svcCtx.DB.MemberNotice.Query().
		Where(entnotice.OperatorCodeEQ(request.OperatorCode), entnotice.SourceCodeEQ(request.SourceCode),
			entnotice.EventNoEQ(request.EventNo)).
		Only(l.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestHash != hash {
		return nil, status.Error(codes.AlreadyExists, "事件编号已使用，请勿更改原事件内容")
	}
	return &membernoticepb.SubmitNoticeEventResponse{
		MessageId:   row.ID,                    // 首次保存的通知主键。
		SavedAt:     row.CreatedAt.UnixMilli(), // 返回首次保存时间，不因重复提交变化。
		IsDuplicate: true,                      // 不重新生成、覆盖正文或新增收件。
		EventNo:     request.EventNo,           // 原业务编号。
	}, nil
}

// eventCreateInput 首次提交才检查相对时间并渲染，生成快照交现有事务保存，不自行发送提醒。
func eventCreateInput(request *membernotice.EventRequest, now time.Time) (*membernotice.CreateRequest, error) {
	input := membernotice.CreateRequest{
		RequestNo:   membernotice.EventRequestNo(request.SourceCode, request.EventNo), // 隔离不同业务同号。
		MemberIDs:   []int64{request.MemberID},                                        // 每个自动事件明确一个接收会员。
		ScheduledAt: request.ScheduledAt,                                              // 通知计划时间，不等于奖金领取时间。
		ExpiresAt:   request.ExpiresAt,                                                // 原事件有效期。
	}
	if err := membernotice.ValidateTime(&input, now); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	content, err := membernotice.RenderTemplate(request.EventType, request.Params) // 生成全部三语言标题正文。
	if err != nil {
		return nil, status.Error(codes.Internal, "会员通知模板暂不可用")
	}
	input.Titles = content.Titles     // 已渲染内容作为历史快照保存。
	input.Contents = content.Contents // 后续模板变化不影响原文。
	return &input, nil
}
