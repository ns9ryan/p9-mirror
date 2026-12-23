package lucifergaming

type ReqAuthenticate struct {
	Uuid     string `json:"uuid"`     // 每次請求唯一 UUID，由 Operator 產生
	Username string `json:"username"` // 使用者名稱（同其它 Wallet API 的 username）
	Token    string `json:"token"`    // 從遊戲啟動時取得的 Session Token
}

type ResAuthenticate struct {
	Uuid    string `json:"uuid"`              // 原請求的 UUID
	Status  string `json:"status"`            // 處理結果狀態
	Message string `json:"message,omitempty"` // （可選）錯誤或成功的提示訊息
}

type ResWallet struct {
	Uuid   string        `json:"uuid"`   // 请求唯一 UUID
	Status string        `json:"status"` // 响应状态，例如 SC_OK
	Data   ResWalletData `json:"data,omitempty"`
}
type ResWalletV2 struct {
	Uuid   string  `json:"uuid"`   // 请求唯一 UUID
	Status string  `json:"status"` // 响应状态，例如 SC_OK
	Data   results `json:"data,omitempty"`
}
type results struct {
	Results []ResWalletData `json:"results"`
}
type ResWalletData struct {
	Username       string  `json:"username"`       // 用户名
	Currency       string  `json:"currency"`       // ISO-4217 货币代码
	Balance        float64 `json:"balance"`        // 用户钱包余额
	ReTransmission bool    `json:"retransmission"` // 钱包交易时间戳（毫秒）
}

type ReqWalletBalance struct {
	Uuid     string `json:"uuid"`     // 每个 API 请求的唯一 UUID
	Username string `json:"username"` // 在运营商系统中的用户名
	Currency string `json:"currency"` // ISO-4217 货币代码，例如 USD
	Token    string `json:"token"`    // OneAPI 集成生成的用户会话令牌
}

type ReqWalletBet struct {
	Uuid                  string        `json:"uuid"`                    // 每个 API 请求的唯一 UUID
	Username              string        `json:"username"`                // 在运营商系统中的用户名
	TransactionID         string        `json:"transactionId"`           // 此交易的唯一 ID
	BetID                 string        `json:"betId"`                   // 此下注请求交易的唯一 ID
	ExternalTransactionID string        `json:"externalTransactionId"`   // 游戏供应商提供的外部交易 ID
	Amount                float64       `json:"amount"`                  // 下注金额
	Currency              string        `json:"currency"`                // ISO-4217 货币代码
	Token                 string        `json:"token"`                   // OneAPI 集成生成的用户会话令牌
	GameCode              string        `json:"gameCode"`                // 游戏代码
	ProviderCode          string        `json:"providerCode"`            // 供应商代码，例如 red_eagle
	RoundID               string        `json:"roundId"`                 // 游戏回合 ID
	Timestamp             int64         `json:"timestamp"`               // 交易 Unix 时间戳（毫秒）
	GameWagerInfo         GameWagerInfo `json:"gameWagerInfo,omitempty"` // 可选：游戏投注信息（JSON 字符串）
}

type ReqWalletBetResult struct {
	Uuid                  string        `json:"uuid"`                    // 请求唯一 UUID
	Username              string        `json:"username"`                // 在运营商系统中的用户名
	TransactionID         string        `json:"transactionId"`           // 此交易的唯一 ID
	BetID                 string        `json:"betId"`                   // 此下注请求交易的唯一 ID
	ExternalTransactionID string        `json:"externalTransactionId"`   // 游戏供应商提供的外部交易 ID
	RoundID               string        `json:"roundId"`                 // 游戏回合 ID
	BetAmount             float64       `json:"betAmount"`               // 下注金额
	WinAmount             float64       `json:"winAmount"`               // 赢取金额，>0 时钱包贷记
	EffectiveTurnover     float64       `json:"effectiveTurnover"`       // 有效投注额
	WinLoss               float64       `json:"winLoss"`                 // 绝对赢/亏金额
	JackpotAmount         float64       `json:"jackpotAmount"`           // 奖池金额，>0 时钱包贷记
	RefundAmount          float64       `json:"refundAmount"`            // 退款金额，>0 时钱包贷记
	ResultType            string        `json:"resultType"`              // 交易类型: WIN/BET_WIN/BET_LOSE/LOSE/END
	IsFreespin            int           `json:"isFreespin"`              // 是否免费旋转 0/1
	IsEndRound            int           `json:"isEndRound"`              // 是否回合结束 0/1
	Currency              string        `json:"currency"`                // ISO-4217 货币代码
	Token                 string        `json:"token"`                   // OneAPI 用户会话令牌
	GameCode              string        `json:"gameCode"`                // 游戏代码
	ProviderCode          string        `json:"providerCode"`            // 供应商代码，例如 red_eagle
	BetTime               int64         `json:"betTime"`                 // 下注时间戳（毫秒）
	SettledTime           int64         `json:"settledTime"`             // 结算时间戳（毫秒）
	GameWagerInfo         GameWagerInfo `json:"gameWagerInfo,omitempty"` // 可选：游戏投注信息（JSON 字符串）

}

type ReqWalletBatchOperation struct {
	Uuid         string                        `json:"uuid"`         // 请求唯一 UUID
	GameCode     string                        `json:"gameCode"`     // 游戏代码
	ProviderCode string                        `json:"providerCode"` // 供应商代码，例如 red_eagle
	RoundID      string                        `json:"roundId"`      // 游戏回合 ID
	Data         []ReqWalletBatchOperationData `json:"data"`         // 批量操作数据列表，每项包含交易详情
}
type ReqWalletBatchOperationData struct {
	OperateType           string        `json:"operateType"`             // 操作类型
	Username              string        `json:"username"`                // 用户名（运营商系统）
	Currency              string        `json:"currency"`                // ISO-4217 货币代码
	Token                 string        `json:"token"`                   // OneAPI 用户会话令牌
	TransactionId         string        `json:"transactionId"`           // 交易唯一 ID
	ExternalTransactionId string        `json:"externalTransactionId"`   // 游戏供应商提供的外部交易 ID
	BetId                 string        `json:"betId"`                   // 下注交易 ID，用于回滚钱包
	RefTransactionId      string        `json:"refTransactionId"`        // 参考交易 ID，用于标识被回滚的原始交易
	Amount                float64       `json:"amount"`                  // 金额: 正数增加余额, 负数扣减余额
	Betamount             float64       `json:"betamount"`               // 下注金额
	EffectiveTurnover     float64       `json:"effectiveTurnover"`       // 有效投注额
	Winloss               float64       `json:"winloss"`                 // 绝对赢/亏金额
	JackpotAmount         float64       `json:"jackpotAmount"`           // 奖池金额，>0 时钱包贷记
	RefundAmount          float64       `json:"refundAmount"`            // 退款金额，>0 时钱包贷记
	ResultType            string        `json:"resultType"`              // 交易类型: WIN/BET_WIN/BET_LOSE/LOSE/END
	IsFreespin            int           `json:"isFreespin"`              // 是否免费旋转 0/1
	IsEndRound            int           `json:"isEndRound"`              // 是否回合结束 0/1
	Timestamp             int64         `json:"timestamp"`               // Unix 时间戳（毫秒）
	GameWagerInfo         GameWagerInfo `json:"gameWagerInfo,omitempty"` // 可选：游戏投注信息（JSON 字符串）
}

type ReqWalletRollback struct {
	Uuid                  string        `json:"uuid"`                    // 请求唯一 UUID
	TransactionID         string        `json:"transactionId"`           // 交易唯一 ID
	BetID                 string        `json:"betId"`                   // 下注交易 ID，用于回滚钱包
	ExternalTransactionID string        `json:"externalTransactionId"`   // 游戏供应商提供的外部交易 ID
	RoundID               string        `json:"roundId"`                 // 游戏回合 ID
	GameCode              string        `json:"gameCode"`                // 游戏代码
	ProviderCode          string        `json:"providerCode"`            // 供应商代码，例如 red_eagle
	Username              string        `json:"username"`                // 用户名（运营商系统）
	Currency              string        `json:"currency"`                // ISO-4217 货币代码
	Amount                float64       `json:"amount"`                  // 回滚金额: 正数增加余额, 负数扣减余额
	RefTransactionId      string        `json:"refTransactionId"`        // 参考交易 ID，用于标识被回滚的原始交易
	Timestamp             int64         `json:"timestamp"`               // Unix 时间戳（毫秒）
	GameWagerInfo         GameWagerInfo `json:"gameWagerInfo,omitempty"` // 可选：游戏投注信息（JSON 字符串）
}

type ReqWalletAdjustment struct {
	Uuid                  string        `json:"uuid"`                    // 请求唯一 UUID
	Username              string        `json:"username"`                // 用户名（运营商系统）
	TransactionID         string        `json:"transactionId"`           // 交易唯一 ID
	ExternalTransactionID string        `json:"externalTransactionId"`   // 游戏供应商提供的外部交易 ID
	RoundID               string        `json:"roundId"`                 // 上一次交易所属回合 ID
	Amount                float64       `json:"amount"`                  // 调整金额: 正数增加余额, 负数扣减余额
	Currency              string        `json:"currency"`                // ISO-4217 货币代码
	GameCode              string        `json:"gameCode"`                // 游戏代码
	ProviderCode          string        `json:"providerCode"`            // 供应商代码，例如 red_eagle
	Timestamp             int64         `json:"timestamp"`               // Unix 时间戳（毫秒）
	GameWagerInfo         GameWagerInfo `json:"gameWagerInfo,omitempty"` // 可选：游戏投注信息（JSON 字符串）
}

type GameWagerInfo struct {
	GameType         string `json:"gameType"`         // 下注线数
	Status           string `json:"status"`           // 每线下注金额
	Bets             []Bets `json:"bets"`             // 总下注金额
	RefundReason     string `json:"refundReason"`     // 退款原因
	RefundReasonCode int    `json:"refundReasonCode"` // 退款原因代码
	RollbackType     string `json:"rollbackType"`     // 回滚类型
}

type Bets struct {
	BetID       string `json:"bet_id"`       // 下注 ID
	BetContent  string `json:"bet_content"`  // 每线下注内容
	SportType   string `json:"sport_type"`   // 运动类型
	Selection   string `json:"selection"`    // 选择项
	Matchup     string `json:"matchup"`      // 比赛 ID
	MarketType  string `json:"market_type"`  // 市场类型
	EventName   string `json:"event_name"`   // 事件名称
	EventTime   int64  `json:"event_time"`   // 事件时间
	Odds        string `json:"odds"`         // 赔率
	MatchResult string `json:"match_result"` // 比赛结果
}
