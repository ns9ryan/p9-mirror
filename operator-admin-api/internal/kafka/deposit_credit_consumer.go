package kafka

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-queue/kq"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/queue"
	"github.com/zeromicro/go-zero/core/service"
	"oa.98ent.com/p9/common/ctxdata"
	xkafka "oa.98ent.com/p9/common/xkafka"
	"oa.98ent.com/p9/common/xkafka/topic"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/depositpb"
)

const (
	defaultDepositCreditGroup    = "operator-admin-api-deposit-credit"
	defaultDepositCreditDLQGroup = "operator-admin-api-deposit-credit-dlq"

	// maxRetries 主消费者失败后的最大重试次数（含第一次调用）
	maxRetries = 5
	// retryInterval 每次重试间隔
	retryInterval = 5 * time.Second
	// dlqRetries DLQ 消费者的最大重试次数
	dlqRetries = 3
	// dlqRetryInterval DLQ 消费者每次重试间隔（低频）
	dlqRetryInterval = 2 * time.Minute
)

// depositCreditPayload 与 crm-rpc activity_event_handler.go 中 depositPayload 对应。
// 仅声明消费端用到的字段，多余字段忽略。
type depositCreditPayload struct {
	MemberGlobalID string `json:"member_global_id"` // 会员全局 ID
	OrderNo        string `json:"order_no"`         // 存款订单号，幂等 key
	Currency       string `json:"currency"`         // 结算币种
	Amount         int64  `json:"amount"`           // 实际到账金额（扣手续费后）
	OrderID        int64  `json:"order_id"`         // 存款订单 ID（日志用）
	MemberID       int64  `json:"member_id"`        // 会员 ID（日志用）
	OperatorCode   string `json:"operator_code"`    // 厅主编码（日志用）
}

// StartDepositCreditConsumers 启动主消费者和 DLQ 消费者。
// 返回两个 MessageQueue，均须在进程退出前调用 Stop。
func StartDepositCreditConsumers(brokers []string, group string, walletRpc memberwallet.MemberWallet) []queue.MessageQueue {
	if len(brokers) == 0 {
		logx.Info("[deposit-credit] Kafka brokers 未配置，跳过启动存款入账消费者")
		return nil
	}
	if walletRpc == nil {
		logx.Error("[deposit-credit] walletRpc 为 nil，跳过启动存款入账消费者")
		return nil
	}
	if group == "" {
		group = defaultDepositCreditGroup
	}
	dlqGroup := group + "-dlq"

	// 主消费者：内部重试 5 次，全失败投 DLQ
	mainConf := kq.KqConf{
		ServiceConf: service.ServiceConf{},
		Brokers:     brokers,
		Group:       group,
		Topic:       topic.GameUserDepositOrderApproved,
		Offset:      "first",
		Consumers:   1,
		Processors:  2,
		ForceCommit: false,
		MinBytes:    1,
		MaxBytes:    10485760,
	}

	// DLQ 消费者：低频重试，全失败只告警不再投递
	dlqConf := kq.KqConf{
		ServiceConf: service.ServiceConf{},
		Brokers:     brokers,
		Group:       dlqGroup,
		Topic:       topic.GameUserDepositOrderApprovedDLQ,
		Offset:      "first",
		Consumers:   1,
		Processors:  1,
		ForceCommit: false,
		MinBytes:    1,
		MaxBytes:    10485760,
	}

	// 用同一个 xkafka.Producer 投 DLQ
	dlqProducer := xkafka.NewProducer(brokers, nil)

	mainQ := xkafka.Consume(mainConf, newDepositCreditHandler(walletRpc, dlqProducer))
	dlqQ := xkafka.Consume(dlqConf, newDepositCreditDLQHandler(walletRpc))

	logx.Infof("[deposit-credit] 主消费者已启动: topic=%s group=%s", mainConf.Topic, group)
	logx.Infof("[deposit-credit] DLQ消费者已启动: topic=%s group=%s", dlqConf.Topic, dlqGroup)

	return []queue.MessageQueue{mainQ, dlqQ}
}

// StartAndWatchDepositCreditConsumers 启动主消费者和 DLQ 消费者，并注册 SIGINT/SIGTERM 信号优雅停止。
// 进程收到退出信号时自动调用 xkafka.StopMany，调用方无需额外处理。
// 返回值供外部保留引用（可选），通常只需存入 ServiceContext 供健康检查使用。
func StartAndWatchDepositCreditConsumers(brokers []string, group string, walletRpc memberwallet.MemberWallet) []queue.MessageQueue {
	qs := StartDepositCreditConsumers(brokers, group, walletRpc)
	if len(qs) == 0 {
		return nil
	}
	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
		<-quit
		xkafka.StopMany(qs)
	}()
	return qs
}

// creditWithRetry 调用钱包 RPC，内部按 maxAttempts 重试，每次间隔 interval。
// ctx 被取消时立即停止。全部失败时返回最后一个 error。
func creditWithRetry(
	ctx context.Context,
	walletRpc memberwallet.MemberWallet,
	req *depositpb.DepositCreditRequest,
	maxAttempts int,
	interval time.Duration,
	logPrefix string,
) error {
	logger := logx.WithContext(ctx)

	// 解耦父 ctx 的取消信号，但保留所有 context 值（claims、trace 等）。
	// 这样在 consumer 关闭时，当前正在进行的 wallet RPC 调用不会被强制中断。
	valCtx := context.WithoutCancel(ctx)

	var lastErr error
	for i := 1; i <= maxAttempts; i++ {
		creditCtx, cancel := context.WithTimeout(valCtx, 10*time.Second)
		_, err := walletRpc.DepositCredit(creditCtx, req)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		logger.Errorf("%s 第%d/%d次失败: order_no=%s err=%v",
			logPrefix, i, maxAttempts, req.DepositOrderNo, err)
		if i < maxAttempts {
			select {
			case <-ctx.Done():
				// 父 ctx 已取消（consumer 关闭），不再等待下次重试间隔，直接返回失败
				return lastErr
			case <-time.After(interval):
			}
		}
	}
	return lastErr
}

// newDepositCreditHandler 主消费者回调。
// 内部重试 maxRetries 次，全失败后把原始消息投到 DLQ 并提交 offset（放行 partition）。
func newDepositCreditHandler(walletRpc memberwallet.MemberWallet, dlqProducer *xkafka.Producer) xkafka.Handler {
	logger := logx.WithContext(context.Background())

	return func(ctx context.Context, msg xkafka.Message) error {
		data, raw, ok := decodeDepositCreditMsg(logger, msg)
		if !ok {
			// 永久错误（格式非法），跳过
			return nil
		}

		// 注入厅身份：钱包服务通过 gRPC metadata 中的 x-operator-code 校验调用方身份
		ctx = ctxdata.WithOperatorCode(ctx, data.OperatorCode)

		operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("deposit_credit:"+data.OrderNo))
		req := &depositpb.DepositCreditRequest{
			MemberGlobalId: data.MemberGlobalID,
			OperationId:    operationID.String(),
			DepositOrderNo: data.OrderNo,
			CurrencyCode:   data.Currency,
			Amount:         data.Amount,
		}

		err := creditWithRetry(ctx, walletRpc, req, maxRetries, retryInterval, "[deposit-credit]")
		if err == nil {
			logger.Infof("[deposit-credit] 钱包入账成功: order_no=%s member_id=%d amount=%d",
				data.OrderNo, data.MemberID, data.Amount)
			return nil
		}

		// 5 次全失败，投 DLQ
		logger.Errorf("[deposit-credit] 重试%d次仍失败，投入DLQ: order_no=%s member_id=%d err=%v",
			maxRetries, data.OrderNo, data.MemberID, err)
		if dlqErr := dlqProducer.PushWithKey(
			ctx,
			topic.GameUserDepositOrderApprovedDLQ,
			data.OperatorCode,
			raw,
		); dlqErr != nil {
			// DLQ 投递失败：返回 error 让 xkafka 不提交 offset，下次重启重试整个流程
			logger.Errorf("[deposit-credit] 投入DLQ失败，将在重启后重试: order_no=%s err=%v",
				data.OrderNo, dlqErr)
			return dlqErr
		}

		// DLQ 投递成功：提交 offset，partition 继续往下消费
		logger.Infof("[deposit-credit] 已投入DLQ等待补偿: order_no=%s member_id=%d operator_code=%s",
			data.OrderNo, data.MemberID, data.OperatorCode)
		return nil
	}
}

// newDepositCreditDLQHandler DLQ 消费者回调。
// 低频重试 dlqRetries 次，全失败后只打 ERROR 告警，提交 offset 不再自动重试（等人工处理）。
func newDepositCreditDLQHandler(walletRpc memberwallet.MemberWallet) xkafka.Handler {
	logger := logx.WithContext(context.Background())

	return func(ctx context.Context, msg xkafka.Message) error {
		data, _, ok := decodeDepositCreditMsg(logger, msg)
		if !ok {
			return nil
		}

		// 注入厅身份：钱包服务通过 gRPC metadata 中的 x-operator-code 校验调用方身份
		ctx = ctxdata.WithOperatorCode(ctx, data.OperatorCode)

		operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("deposit_credit:"+data.OrderNo))
		req := &depositpb.DepositCreditRequest{
			MemberGlobalId: data.MemberGlobalID,
			OperationId:    operationID.String(),
			DepositOrderNo: data.OrderNo,
			CurrencyCode:   data.Currency,
			Amount:         data.Amount,
		}

		err := creditWithRetry(ctx, walletRpc, req, dlqRetries, dlqRetryInterval, "[deposit-credit-dlq]")
		if err == nil {
			logger.Infof("[deposit-credit-dlq] DLQ补偿入账成功: order_no=%s member_id=%d amount=%d",
				data.OrderNo, data.MemberID, data.Amount)
			return nil
		}

		// DLQ 重试也全部失败，打 ERROR 告警，提交 offset，等人工处理
		logger.Errorf("[deposit-credit-dlq] 【需要人工处理】DLQ补偿失败: order_no=%s member_id=%d member_global_id=%s amount=%d currency=%s operation_id=%s err=%v",
			data.OrderNo, data.MemberID, data.MemberGlobalID, data.Amount, data.Currency, operationID.String(), err)
		return nil
	}
}

// decodeDepositCreditMsg 解析消息，返回业务数据、原始 value 字符串和是否成功。
// 解析失败时内部打日志，调用方直接 return nil 跳过。
func decodeDepositCreditMsg(logger logx.Logger, msg xkafka.Message) (data depositCreditPayload, raw string, ok bool) {
	raw = msg.Value
	kp, err := xkafka.DecodePayload([]byte(msg.Value))
	if err != nil {
		logger.Errorf("[deposit-credit] 解析Payload信封失败，跳过: topic=%s offset=%d err=%v",
			msg.Topic, msg.Offset, err)
		return
	}
	if err = json.Unmarshal(kp.Data, &data); err != nil {
		logger.Errorf("[deposit-credit] 解析业务Payload失败，跳过: topic=%s offset=%d err=%v",
			msg.Topic, msg.Offset, err)
		return
	}
	if data.MemberGlobalID == "" || data.OrderNo == "" || data.Currency == "" {
		logger.Errorf("[deposit-credit] Payload缺少必要字段，跳过: order_no=%q member_global_id=%q",
			data.OrderNo, data.MemberGlobalID)
		return
	}
	if data.Amount <= 0 {
		logger.Errorf("[deposit-credit] actual_received_amount无效，跳过: order_no=%s amount=%d",
			data.OrderNo, data.Amount)
		return
	}
	ok = true
	return
}
