package order

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// ==================== 订单事件提交 ====================

var (
	errStateNotLoaded = errors.New("order: state not loaded")           // 尚未核实订单状态
	errCommitPending  = errors.New("order: previous commit unresolved") // 上一项提交结果未知
)

// pendingCommit 定位提交结果未知的操作
type pendingCommit struct {
	RequestID      uuid.UUID // 原请求 ID
	OrderIndex     int       // 订单组下标
	OperationIndex int       // 组内操作下标
	Version        int64     // 等待核实的目标版本
}

// commitEvent 在 Actor 内串行提交一项变更
// publishCtx 由服务管理, 不使用 RPC 请求的取消信号
func (a *Actor) commitEvent(publishCtx context.Context, e event.OrderEvent) error {
	// 未决期间禁止重发或提交下一项
	if a.pending != nil {
		return errCommitPending
	}

	if !a.stateLoaded {
		return errStateNotLoaded
	}

	// 先生成候选状态, 保留最后确认的状态
	next, err := a.state.nextState(e)
	if err != nil {
		return err
	}

	// Publisher 负责校验事件协议并同步等待 Kafka 确认
	pos, err := a.publisher.Publish(publishCtx, e)
	switch {
	// 确认成功后即使调用方已停止等待也必须推进状态
	case err == nil:
		a.state = next

	// 同一个错误可能同时匹配 ErrPublishUnknown 和 DeadlineExceeded
	case errors.Is(err, kafka.ErrPublishUnknown):
		a.pending = &pendingCommit{
			RequestID:      e.RequestID,      // 原请求 ID
			OrderIndex:     e.OrderIndex,     // 订单组下标
			OperationIndex: e.OperationIndex, // 组内操作下标
			Version:        next.Version,     // 等待核实的目标版本
		}
	}

	logCommit(e, pos, err)
	return err
}

// logCommit 区分已确认版本和未确认的目标版本
func logCommit(e event.OrderEvent, pos kafka.RecordPosition, err error) {
	fields := make([]logx.LogField, 0, 10)
	fields = append(fields,
		logx.Field("request_id", e.RequestID.String()),
		logx.Field("operator_code", e.OperatorCode),
		logx.Field("order_no", e.OrderNo),
		logx.Field("order_index", e.OrderIndex),
		logx.Field("operation_index", e.OperationIndex),
		logx.Field("operation_type", e.OperationType.String()),
	)

	if err != nil {
		fields = append(fields,
			logx.Field("target_version", e.Change.Version),
			logx.Field("commit_pending", errors.Is(err, kafka.ErrPublishUnknown)),
			logx.Field("error", err.Error()),
		)
		logx.Errorw("order event not confirmed", fields...)
		return
	}

	fields = append(fields,
		logx.Field("version", e.Change.Version),
		logx.Field("topic", pos.Topic),
		logx.Field("partition", pos.Partition),
		logx.Field("offset", pos.Offset),
	)
	logx.Infow("order event committed", fields...)
}

// ==================== 候选状态 ====================

// nextState 在状态副本上校验原状态并计算变更结果
func (s State) nextState(e event.OrderEvent) (State, error) {
	if s.Key.OperatorCode != e.OperatorCode || s.Key.OrderNo != e.OrderNo {
		return State{}, errors.New("order: event key mismatch")
	}

	// 只接受紧接当前版本的变更
	c := e.Change
	if c == nil || c.Version <= 0 || c.Version-1 != s.Version {
		return State{}, errors.New("order: nonconsecutive event version")
	}

	switch e.OperationType {
	// 仅在加载流程已确认不存在时创建
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER:
		if s.Version != 0 || s.Status != orderpb.OrderStatus_ORDER_STATUS_UNSPECIFIED {
			return State{}, errors.New("order: order already exists")
		}

		d := e.CreateData
		if d == nil || d.BetAmount == nil {
			return State{}, errors.New("order: incomplete creation data")
		}

		s.MemberGlobalID = d.MemberGlobalID                    // 会员全局唯一标识
		s.ProviderCode = d.ProviderCode                        // 游戏厂商编码
		s.CategoryCode = d.CategoryCode                        // 游戏分类编码
		s.GameCode = d.GameCode                                // 游戏编码
		s.GameRoundNo = copyValue(d.GameRoundNo)               // 游戏局号
		s.BetAmount = *d.BetAmount                             // 投注金额
		s.GameBetOperationID = copyValue(d.GameBetOperationID) // GameBet 钱包操作 ID
		s.BetAt = time.UnixMilli(d.BetAt).UTC()                // 投注时间

	// 仅待结算订单允许结算或取消
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER,
		operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET:
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT {
			return State{}, errors.New("order: expected pending settlement")
		}

	// 仅已结算订单允许结算回滚
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT:
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_SETTLED {
			return State{}, errors.New("order: expected settled order")
		}

	// 仅已取消订单允许恢复投注
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_RESTORE_BET:
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_CANCELED {
			return State{}, errors.New("order: expected canceled order")
		}

	default:
		return State{}, errors.New("order: unsupported operation")
	}

	// 每次完整覆盖可变字段, 回滚时清空结算数据
	s.Version = c.Version                        // 订单状态版本号
	s.Status = c.Status                          // 当前订单状态
	s.MemberWinLoss = copyValue(c.MemberWinLoss) // 会员净输赢
	s.SettledAt = nil                            // 结算时间
	if c.SettledAt != nil {
		settledAt := time.UnixMilli(*c.SettledAt).UTC()
		s.SettledAt = &settledAt
	}

	return s, nil
}

// copyValue 避免订单状态与临时事件共用可选字段的指针
func copyValue[T any](p *T) *T {
	if p == nil {
		return nil
	}

	v := *p
	return &v
}
