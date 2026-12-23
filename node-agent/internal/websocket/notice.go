package websocket

import (
	"context"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-agent/internal/config"
	"oa.98ent.com/p9/operator-message/rpc/client/noticeservice"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/noticepb"
	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/pkg/noticews"
)

// StartNotices 开启独立通知后台；默认关闭，配置或连接失败只记录日志，不停止原节点连接。
// 返回停止函数取消并等待通知后台；收到正文调用分站保存RPC，返回对应保存回执。
func StartNotices(ctx context.Context, conf config.Config, rpc noticeservice.NoticeService) func() {
	if !conf.NoticeWS.Enabled {
		return func() {}
	}
	// 复用通知客户端的参数校验，构造阶段不拨号；当前节点的一条连接可接收多个分站。
	client, err := noticews.NewClient(noticews.Config{
		URL:           conf.NoticeWS.URL,           // 独立通知入口，不修改原节点任务连接。
		NodeCode:      conf.NodeCode,               // 复用原节点编码，一条连接接收该节点的所有分站。
		AuthSecret:    conf.AuthSecret,             // 复用原节点认证密钥。
		MaxAttempts:   conf.NoticeWS.MaxAttempts,   // 连续连接失败达到上限后停止。
		RetryInterval: conf.NoticeWS.RetryInterval, // 重连间隔毫秒数。
		OnReceive: func(ctx context.Context, in notice.DispatchData) notice.ReceiptData {
			return noticeReceipt(ctx, rpc, conf.NoticeWS.RpcSecret, in) // 调用operator-message保存并转换成功或失败回执。
		}, // RPC核实保存后才返回成功回执。
	})
	if err != nil {
		logx.WithContext(ctx).Errorw("节点通知WS配置无效，通知后台未启动", logx.Field("error", err))
		return func() {}
	}
	noticeCtx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		client.Run(noticeCtx) // 实际后台连接node-dispatch通知入口，不占用原运维WS读取循环。
	}()
	return func() {
		// 先取消拨号、读取和等待重试，再等通知协程退出，不遗留后台连接。
		cancel()
		workers.Wait()
	}
}

// receiveNotice 直接调用分站消息RPC保存；缺依赖或超时返回明确错误，不接触原任务执行器。
func receiveNotice(ctx context.Context, rpc noticeservice.NoticeService, secret string, in notice.DispatchData) (*noticepb.ReceiveNoticeResponse, error) {
	if rpc == nil {
		return nil, status.Error(codes.Unavailable, "分站消息RPC未配置，通知未保存")
	}
	if secret == "" || len(secret) > 256 {
		return nil, status.Error(codes.FailedPrecondition, "分站消息RPC凭据未配置或无效")
	}
	if in.OperatorCode == "" || in.Maintenance != nil {
		return nil, status.Error(codes.PermissionDenied, "通知分站身份或类型不匹配")
	}
	rpcCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 单次保存等待上限；超时不代表数据库一定未保存。
	defer cancel()
	rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "x-notice-service-key", secret) // 附带共用服务凭据，不传入通知正文。
	// 调用operator-message，目标分站由已认证的调度节点连接下发，正文保留原投递编号。
	result, err := rpc.Receive(rpcCtx, noticeRequest(in))
	if err != nil {
		logx.WithContext(ctx).Errorw("调用分站通知保存RPC失败",
			logx.Field("delivery_no", in.DeliveryNo), logx.Field("code", status.Code(err).String()))
		return nil, status.Error(status.Code(err), "分站通知保存RPC失败，保存结果待确认")
	}
	if result.GetMessageId() != in.MessageID || result.GetDeliveryNo() != in.DeliveryNo ||
		result.GetOperatorCode() != in.OperatorCode || result.GetNoticeId() <= 0 || result.GetReceivedAt() <= 0 {
		return nil, status.Error(codes.Internal, "分站通知保存RPC返回结果不匹配")
	}
	logx.WithContext(ctx).Infow("分站通知已由RPC确认保存，准备回传回执",
		logx.Field("message_id", result.MessageId), logx.Field("delivery_no", result.DeliveryNo),
		logx.Field("operator_code", result.OperatorCode), logx.Field("is_duplicate", result.IsDuplicate))
	return result, nil
}

// noticeReceipt 只返回通用失败原因；超时和服务不可用保留原编号重试，不把内部错误发给调度。
func noticeReceipt(ctx context.Context, rpc noticeservice.NoticeService, secret string, in notice.DispatchData) notice.ReceiptData {
	receipt := notice.ReceiptData{
		MessageID:    in.MessageID,    // 原总站通知ID。
		DeliveryNo:   in.DeliveryNo,   // 原投递编号。
		OperatorCode: in.OperatorCode, // 调度按节点归属下发的分站。
	}
	result, err := receiveNotice(ctx, rpc, secret, in) // 只有RPC核实了通知归属及保存结果，才允许返回成功回执。
	if err == nil {
		receipt.Success = true
		receipt.ReceivedAt = result.ReceivedAt
		return receipt
	}
	receipt.ErrorMessage = "分站通知保存失败"
	switch status.Code(err) {
	case codes.InvalidArgument, codes.AlreadyExists, codes.PermissionDenied,
		codes.Unauthenticated, codes.FailedPrecondition:
		receipt.Retryable = false
	default:
		receipt.Retryable = true
	}
	return receipt
}

// noticeRequest 转换通知到分站RPC类型，不复制通知业务实现或依赖其他服务的Proto导入。
func noticeRequest(in notice.DispatchData) *noticepb.ReceiveNoticeRequest {
	request := &noticepb.ReceiveNoticeRequest{
		MessageId:    in.MessageID,    // 总站通知ID。
		DeliveryNo:   in.DeliveryNo,   // 原投递编号，重试沿用。
		OperatorId:   in.OperatorID,   // 总站分站ID。
		OperatorCode: in.OperatorCode, // 已核对通知连接所属分站。
		Type:         string(in.Type), // 当前官方通知。
		ExpiresAt:    in.ExpiresAt,    // Unix毫秒，0永久有效。
		SenderId:     in.SenderID,     // 原总站创建人。
		SentAt:       in.SentAt,       // 本次提交时间。
	}
	for _, text := range in.Titles {
		request.Titles = append(request.Titles, &noticepb.NoticeText{
			LanguageCode: text.LanguageCode, // 标题语言。
			Text:         text.Text,         // 标题原文。
		})
	}
	for _, text := range in.Contents {
		request.Contents = append(request.Contents, &noticepb.NoticeText{
			LanguageCode: text.LanguageCode, // 正文语言。
			Text:         text.Text,         // 正文原文。
		})
	}
	return request
}
