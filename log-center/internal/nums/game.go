// 本文件定义游戏审计快照中使用的枚举。
package nums

// GameComponentType 表示首页版面组件类型，取值来自组件快照。
type GameComponentType string

const (
	GameComponentGrid GameComponentType = "game_grid" // 游戏网格
)

// GameStatus 表示总站游戏、分类、渠道和供应商的状态。
type GameStatus int

const (
	GameEnabled  GameStatus = 1 // 启用
	GameDisabled GameStatus = 2 // 停用
)

// OperatorGameStatus 表示分站游戏资源的启禁用状态。
type OperatorGameStatus int

const (
	OperatorGameEnabled  OperatorGameStatus = 1 // 启用
	OperatorGameDisabled OperatorGameStatus = 2 // 禁用
)

// GameTagStatus 表示标签是否参与游戏匹配。
type GameTagStatus int

const (
	GameTagNormal GameTagStatus = 1 // 正常
	GameTagPaused GameTagStatus = 2 // 暂停
)

// GameLayoutStatus 表示首页版面及其组件的启禁用状态。
type GameLayoutStatus int

const (
	GameLayoutEnabled  GameLayoutStatus = 1 // 启用
	GameLayoutDisabled GameLayoutStatus = 2 // 禁用
)

// GameAllocationStatus 表示分站资源分配的目标状态。
type GameAllocationStatus int

const (
	GameAllocationEnabled  GameAllocationStatus = 1 // 启用
	GameAllocationDisabled GameAllocationStatus = 2 // 禁用
)

// GameResourceType 表示资源分配和同步事件使用的业务编码。
type GameResourceType string

const (
	GameResourceGame     GameResourceType = "game"            // 游戏
	GameResourceCategory GameResourceType = "category"        // 游戏分类
	GameResourceChannel  GameResourceType = "channel"         // 游戏渠道
	GameResourceProvider GameResourceType = "provider"        // 游戏供应商
	GameResourceTag      GameResourceType = "tag"             // 游戏标签
	GameResourceLayout   GameResourceType = "homepage_layout" // 游戏首页版面
	GameResourceCurrency GameResourceType = "currency"        // 币种
)
