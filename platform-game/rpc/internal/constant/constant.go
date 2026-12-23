package constant

// 错误码定义 - 遵循Simple Admin规范

// 标准HTTP状态码 - 遵循 core-api 规范
const (
	CodeSuccess         = 0     // 成功
	CodeBadRequest      = 400   // 参数错误
	CodeUnauthorized    = 401   // 未登录/无效token
	CodeForbidden       = 403   // 无权限或资源被禁用
	CodeNotFound        = 404   // 不存在
	CodeAccessExpired   = 498   // access token 过期
	CodeInternalError   = 500   // 内部错误
	CodeInvalidArgument = 40001 // 无效参数
)

// 业务错误码 (10000-19999)
const (
	// 游戏相关
	CodeGameNotFound      = 10001
	CodeGameAlreadyExists = 10002
	CodeInvalidGameStatus = 10003
	CodeGameSyncFailed    = 10004

	// 分类相关
	CodeCategoryNotFound      = 10011
	CodeCategoryAlreadyExists = 10012

	// 厂商相关
	CodeProviderNotFound      = 10021
	CodeProviderAlreadyExists = 10022

	// 渠道相关
	CodeChannelNotFound      = 10031
	CodeChannelAlreadyExists = 10032

	// 币种相关
	CodeCurrencyNotFound = 10041

	// 同步相关
	CodeSyncConflict      = 10051
	CodeSyncPreviewFailed = 10052
	CodeSyncExecuteFailed = 10053
)

// 系统错误码 (20000-29999)
const (
	CodeDatabaseError  = 20001
	CodeInvalidRequest = 20002
	CodeNetworkError   = 20006
)

// 验证错误码 (30000-39999)
const (
	CodeValidationFailed = 30001
	CodeFieldInvalid     = 30002
	CodeFieldRequired    = 30003
)

const (
	ScopeGame         = "game"
	ScopeGameGroup    = "game_group"
	ScopeGameCategory = "game_category"
	ScopeGameVendor   = "game_vendor"
	ScopeGameChannel  = "game_channel"
)

const (
	SyncScopeCategory = "CATEGORY"
	SyncScopeProvider = "PROVIDER"
	SyncScopeChannel  = "CHANNEL"
	SyncScopeGame     = "GAME"
)

const (
	CategoryBiz           = "game.category"
	ProviderBiz           = "game.provider"
	ChannelBiz            = "game.channel"
	GameHomepageLayoutBiz = "game.homepagelayout"
)

const (
	SyncActionCreate = "create"
	SyncActionUpdate = "update"
	SyncActionNoop   = "noop"
)

// 分站资源分配类型
const (
	ResourceTypeGame           = "game"
	ResourceTypeCategory       = "category"
	ResourceTypeChannel        = "channel"
	ResourceTypeProvider       = "provider"
	ResourceTypeTag            = "tag"
	ResourceTypeHomepageLayout = "homepage_layout"
)

const (
	OpenStatus  = 1
	CloseStatus = 2
)

// 首页版面分类图标
const (
	// 热门
	HomepageLayoutHotIcon = "HOT"
	// 扑克
	HomepageLayoutPokerIcon = "POKER"
	// 老虎机
	HomepageLayoutSlotsIcon = "SLOTS"
	// 轮盘
	HomepageLayoutRouletteIcon = "ROULETTE"
	// 骰子
	HomepageLayoutDiceIcon = "DICE"
	// 棋牌
	HomepageLayoutCardsIcon = "CARDS"
	// 体育
	HomepageLayoutSportsIcon = "SPORTS"
	// AI/电竞
	HomepageLayoutEsportsIcon = "ESPORTS"
	// 彩票
	HomepageLayoutLotteryIcon = "LOTTERY"
	// 奖池
	HomepageLayoutJackpotIcon = "JACKPOT"
)
