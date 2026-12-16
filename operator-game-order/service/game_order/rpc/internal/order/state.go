package order

import (
	"time"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// Key 游戏订单唯一业务标识
type Key struct {
	OperatorCode string // 所属厅业务编码
	OrderNo      string // P9内部订单号
}

// State 游戏订单运行时状态
type State struct {
	Key            Key       // 订单唯一标识
	MemberGlobalID uuid.UUID // 会员全局唯一标识

	// 游戏关联信息
	ProviderCode string  // 游戏厂商编码
	CategoryCode string  // 游戏分类编码
	GameCode     string  // 游戏编码
	GameRoundNo  *string // 游戏局号

	// 投注信息
	BetAmount          int64      // 投注金额
	GameBetOperationID *uuid.UUID // GameBet钱包操作唯一标识
	BetAt              time.Time  // 投注时间

	// 订单状态
	Status               orderpb.OrderStatus // 当前订单状态
	MemberWinLoss        *int64              // 会员净输赢
	SettledAt            *time.Time          // 结算时间
	LastOrderOperationID *uuid.UUID          // 当前有效操作ID
	Version              int64               // 订单状态版本号
}
