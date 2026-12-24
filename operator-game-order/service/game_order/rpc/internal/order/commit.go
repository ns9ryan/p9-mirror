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
	errStateNotLoaded = errors.New("order: state not loaded")           // 尚未加载订单状态
	errCommitPending  = errors.New("order: previous commit unresolved") // 上一次提交结果未知
)

// pendingCommit 记录提交结果未知的订单操作
type pendingCommit struct {
	RequestID      uuid.UUID // 原请求 ID
	OrderIndex     int       // 订单组下标
	OperationIndex int       // 组内操作下标
	Version        int64     // 等待核实的目标版本
}

// commitEvent 在 Actor 内串行提交一项订单变更
// publishCtx 由服务管理, 独立于 RPC 请求的超时及取消
func (a *Actor) commitEvent(publishCtx context.Context, e event.OrderEvent) error {
	// 存在未决提交时禁止重发或继续执行后续操作
	if a.pending != nil {
		return errCommitPending
	}

	// 尚未加载订单状态时禁止提交
	if !a.stateLoaded {
		return errStateNotLoaded
	}

	// 计算本次操作后的订单状态, 暂不修改当前内存状态
	next, err := a.state.nextState(e)
	if err != nil {
		return err
	}

	// 校验并发布订单事件, 同步等待 Kafka 写入确认
	pos, err := a.publisher.Publish(publishCtx, e)

	switch {
	// Kafka 确认写入成功后, 即使 RPC 已超时或取消也要更新订单内存状态
	case err == nil:
		a.state = next

	// Kafka 写入结果未知, 记录未决操作并暂停当前订单写入
	case errors.Is(err, kafka.ErrPublishUnknown):
		a.pending = &pendingCommit{
			RequestID:      e.RequestID,      // 原请求 ID
			OrderIndex:     e.OrderIndex,     // 订单组下标
			OperationIndex: e.OperationIndex, // 组内操作下标
			Version:        next.Version,     // 等待核实的目标版本
		}
	}

	// 记录订单事件提交结果
	logCommit(e, pos, err)

	return err
}

// ==================== 订单状态变更 ====================

// nextState 在订单状态副本上校验当前状态并计算变更结果
func (s State) nextState(e event.OrderEvent) (State, error) {
	// 校验事件是否属于当前订单
	if s.Key.OperatorCode != e.OperatorCode || s.Key.OrderNo != e.OrderNo {
		return State{}, errors.New("order: event key mismatch")
	}

	// 每次成功变更必须在当前版本基础上递增 1
	c := e.Change
	if c == nil || c.Version <= 0 || c.Version-1 != s.Version {
		return State{}, errors.New("order: nonconsecutive event version")
	}

	switch e.OperationType {
	// 创建投注
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CREATE_ORDER:
		// 仅允许创建已确认不存在的订单
		if s.Version != 0 || s.Status != orderpb.OrderStatus_ORDER_STATUS_UNSPECIFIED {
			return State{}, errors.New("order: order already exists")
		}

		// 校验创建投注所需的数据
		d := e.CreateData
		if d == nil || d.BetAmount == nil {
			return State{}, errors.New("order: incomplete creation data")
		}

		s.MemberGlobalID = d.MemberGlobalID // 会员全局唯一标识

		// 游戏关联信息
		s.ProviderCode = d.ProviderCode          // 游戏厂商编码
		s.CategoryCode = d.CategoryCode          // 游戏分类编码
		s.GameCode = d.GameCode                  // 游戏编码
		s.GameRoundNo = copyValue(d.GameRoundNo) // 游戏局号

		// 投注信息
		s.BetAmount = *d.BetAmount                             // 投注金额
		s.GameBetOperationID = copyValue(d.GameBetOperationID) // GameBet 钱包操作 ID
		s.BetAt = time.UnixMilli(d.BetAt).UTC()                // 投注时间

	// 结算或取消投注
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_SETTLE_ORDER,
		operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET:
		// 仅允许待结算订单执行
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT {
			return State{}, errors.New("order: expected pending settlement")
		}

	// 结算回滚
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT:
		// 仅允许已结算订单执行
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_SETTLED {
			return State{}, errors.New("order: expected settled order")
		}

	// 恢复投注
	case operationpb.OrderOperationType_ORDER_OPERATION_TYPE_RESTORE_BET:
		// 仅允许已取消订单执行
		if s.Status != orderpb.OrderStatus_ORDER_STATUS_CANCELED {
			return State{}, errors.New("order: expected canceled order")
		}

	default:
		return State{}, errors.New("order: unsupported operation")
	}

	// 完整覆盖订单可变字段, 结算回滚时清空结算数据
	s.Version = c.Version                        // 订单状态版本号
	s.Status = c.Status                          // 当前订单状态
	s.MemberWinLoss = copyValue(c.MemberWinLoss) // 会员净输赢
	s.SettledAt = nil                            // 清空原结算时间

	if c.SettledAt != nil {
		settledAt := time.UnixMilli(*c.SettledAt).UTC()
		s.SettledAt = &settledAt // 结算时间
	}

	return s, nil
}

// ==================== 订单提交日志 ====================

// logCommit 记录订单事件提交结果及 Kafka 消息位置
func logCommit(e event.OrderEvent, pos kafka.RecordPosition, err error) {
	// 请求及订单定位信息
	fields := make([]logx.LogField, 0, 10)
	fields = append(fields,
		logx.Field("request_id", e.RequestID.String()),         // 本次 RPC 请求 ID
		logx.Field("operator_code", e.OperatorCode),            // 所属厅业务编码
		logx.Field("order_no", e.OrderNo),                      // P9 内部订单号
		logx.Field("order_index", e.OrderIndex),                // 订单组下标
		logx.Field("operation_index", e.OperationIndex),        // 组内操作下标
		logx.Field("operation_type", e.OperationType.String()), // 订单操作类型
	)

	// 提交失败或提交结果未知
	if err != nil {
		fields = append(fields,
			logx.Field("target_version", e.Change.Version),                        // 本次提交的目标版本
			logx.Field("commit_pending", errors.Is(err, kafka.ErrPublishUnknown)), // 是否存在未决提交
			logx.Field("error", err.Error()),                                      // 错误信息
		)

		logx.Errorw("order event not confirmed", fields...)
		return
	}

	// Kafka 已确认写入成功
	fields = append(fields,
		logx.Field("version", e.Change.Version), // 已确认的订单版本
		logx.Field("topic", pos.Topic),          // Kafka 事件主题
		logx.Field("partition", pos.Partition),  // 消息所在分区
		logx.Field("offset", pos.Offset),        // 分区内消息偏移量
	)

	logx.Infow("order event committed", fields...)
}

// ==================== 辅助函数 ====================

// copyValue 避免订单状态与临时事件共用可选字段的指针
func copyValue[T any](p *T) *T {
	if p == nil {
		return nil
	}

	v := *p
	return &v
}
