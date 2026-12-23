package wallet

// Code is a result code of the wallet service. The values are game-vendor-service's (common.proto, Code) so the
// gateway's handling of them is unchanged. TODO(order-service): check them against the new service's codes.
type Code int32

const (
	Code_ERROR_UNKNOWN        Code = 0      // 未知错误
	Code_SUCCESS              Code = 1      // 操作成功
	Code_INVALID_VEN_CODE     Code = 100001 // 游戏厂商编号无效
	Code_INVALID_USERNAME     Code = 100002 // 用户名无效
	Code_INVALID_CURRENCY     Code = 100003 // 货币编号无效
	Code_INVALID_GAME_KEY     Code = 100004 // 厂商游戏标识无效
	Code_INVALID_ORDER_KEY    Code = 100005 // 厂商订单标识无效
	Code_INVALID_WALLET       Code = 100006 // 会员钱包无效
	Code_INVALID_ORDER_STATUS Code = 100007 // 订单状态无效
	Code_INVALID_BASIC_PARAM  Code = 100008 // 基础参数无效
	Code_INVALID_USER_ID      Code = 100009 // 用户ID无效
	Code_INVALID_TRANS_ID     Code = 100010 // S9交易号无效
	Code_INVALID_ORDER_ID     Code = 100011 // S9订单号无效
	Code_BALANCE_INSUFFICIENT Code = 200001 // 余额不足
	Code_VENDOR_DISABLED      Code = 200002 // 游戏厂商已停用
	Code_SYSTEM_ERROR         Code = 200003 // 系统错误/内部错误
	Code_ACCOUNT_DISABLED     Code = 200004 // 账号已停用
	Code_GAME_DISABLED        Code = 200005 // 游戏已停用
	Code_ORDER_KEY_DUPLICATE  Code = 200006 // 订单标识/交易号重复
	Code_REDSYNC_LOCK_FAILED  Code = 200007 // redsync 上锁失败
	Code_DATABASE_ERROR       Code = 200008 // 数据库错误
)

// OrderCategory is the kind of an order (game-vendor-service's OrderCategory).
type OrderCategory int32

const (
	OrderCategory_UNKNOWN OrderCategory = 0 // 未知
	OrderCategory_BET     OrderCategory = 1 // 下注
	OrderCategory_TIP     OrderCategory = 2 // 小费
	OrderCategory_ERROR   OrderCategory = 3 // 错误
	OrderCategory_OTHERS  OrderCategory = 4 // 其它
)
