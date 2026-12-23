package saba

import "encoding/json"

// ============================================================
// Envelope: every request from Saba looks like {"key": "...", "message": {...}}
// Decode into Request first, verify Key, then unmarshal Message into the
// type that matches the action.
// ============================================================

type Request struct {
	Key     string          `json:"key"`
	Message json.RawMessage `json:"message"`
}

// ActionPeek lets you read just the action to decide which struct to decode into.
type ActionPeek struct {
	Action string `json:"action"`
}

// ============================================================
// Status codes (Appendix 8). Status is always a STRING in responses.
// ============================================================

const (
	StatusSuccess           = "0"
	StatusDuplicate         = "1"
	StatusParamIncorrect    = "101"
	StatusAccountClosed     = "201"
	StatusAccountLocked     = "202"
	StatusAccountNotExist   = "203"
	StatusAccountSuspend    = "204"
	StatusInvalidCurrency   = "302"
	StatusInvalidUserID     = "303"
	StatusInvalidAmount     = "307"
	StatusInvalidAuthKey    = "311"
	StatusInsufficientFunds = "502"
	StatusNoSuchTicket      = "504"
	StatusNoData            = "505"
	StatusMaintenance       = "903"
	StatusSystemError       = "999"
	StatusTryAgainLater     = "506"
)

// Ticket status values.
// GetTicketInfo returns these in ticketStatus; Settle/Resettle send them in status.
const (
	TicketStatusRunning = "running" // GetTicketInfo only
	TicketStatusWon     = "won"
	TicketStatusLose    = "lose"
	TicketStatusDraw    = "draw"
	TicketStatusVoid    = "void"
	TicketStatusRefund  = "refund"
	TicketStatusReject  = "reject"

	// Settle/Resettle only (sportsbook)
	TicketStatusHalfWon  = "half won"
	TicketStatusHalfLose = "half lose"
)

// ============================================================
// Generic responses
// ============================================================

// StatusResp is the whole response for Settle, Resettle, Unsettle,
// AdjustBalance, and for ANY failure on any endpoint.
// e.g. {"status":"0"} or {"status":"203","msg":"Account is not exist"}
type StatusResp struct {
	Status string `json:"status"`
	Msg    string `json:"msg,omitempty"`
}

// BalanceResp is the success response for ConfirmBet, CancelBet, ConfirmBetParlay.
// Balance is required on success (2 decimals). Use StatusResp for failures.
type BalanceResp struct {
	Status  string  `json:"status"`
	Balance float64 `json:"balance"`
}

// ============================================================
// 1. GetBalance
// ============================================================

type GetBalanceMessage struct {
	Action string `json:"action"`
	UserID string `json:"userId"`
}

type GetBalanceResp struct {
	Status    string  `json:"status"`
	UserID    string  `json:"userId"`
	Balance   float64 `json:"balance"`
	BalanceTs string  `json:"balanceTs"` // ISO8601 GMT-4, e.g. 2018-10-01T09:43:22.959-04:00
}

// ============================================================
// 2. PlaceBet
// ============================================================

type Voucher struct {
	Type            int     `json:"type"` // 1 risk free, 2 odds boost, 4 odds boost giveaway, 5/5001 free bet
	VoucherID       int64   `json:"voucherId,omitempty"`
	GiveAwayID      int64   `json:"giveAwayId,omitempty"`
	GiveAwayName    string  `json:"giveAwayName,omitempty"`
	Quota           float64 `json:"quota,omitempty"`
	BeforeOddsBoost float64 `json:"beforeOddsBoost,omitempty"`
	OddsBoostPoint  float64 `json:"oddsBoostPoint,omitempty"`
}

type PlaceBetMessage struct {
	Action          string    `json:"action"`
	OperationID     string    `json:"operationId"`
	UserID          string    `json:"userId"`
	Currency        int       `json:"currency"`
	MatchID         int64     `json:"matchId"`
	HomeID          int64     `json:"homeId"`
	AwayID          int64     `json:"awayId"`
	HomeName        string    `json:"homeName"`
	AwayName        string    `json:"awayName"`
	KickOffTime     string    `json:"kickOffTime"`
	BetTime         string    `json:"betTime"`
	BetAmount       float64   `json:"betAmount"`
	ActualAmount    float64   `json:"actualAmount"`
	SportType       int       `json:"sportType"`
	SportTypeName   string    `json:"sportTypeName"`
	BetType         int       `json:"betType"`
	BetTypeName     string    `json:"betTypeName"`
	OddsType        int       `json:"oddsType"`
	OddsID          int64     `json:"oddsId"`
	Odds            float64   `json:"odds"`
	BetChoice       string    `json:"betChoice"`
	BetChoiceEn     string    `json:"betChoice_en"`
	UpdateTime      string    `json:"updateTime"`
	LeagueID        int64     `json:"leagueId"`
	LeagueName      string    `json:"leagueName"`
	LeagueNameEn    string    `json:"leagueName_en"`
	SportTypeNameEn string    `json:"sportTypeName_en"`
	BetTypeNameEn   string    `json:"betTypeName_en"`
	HomeNameEn      string    `json:"homeName_en"`
	AwayNameEn      string    `json:"awayName_en"`
	IP              string    `json:"IP"`
	IsLive          bool      `json:"isLive"`
	RefID           string    `json:"refId"`
	TsID            string    `json:"tsId"`
	Point           string    `json:"point"`
	Point2          string    `json:"point2"`
	BetTeam         string    `json:"betTeam"`
	HomeScore       int       `json:"homeScore"`
	AwayScore       int       `json:"awayScore"`
	BAStatus        bool      `json:"baStatus"`
	Excluding       string    `json:"excluding"`
	BetFrom         string    `json:"betFrom"`
	CreditAmount    float64   `json:"creditAmount"`
	DebitAmount     float64   `json:"debitAmount"`
	OddsInfo        string    `json:"oddsInfo"`
	MatchDateTime   string    `json:"matchDateTime"`
	BetRemark       string    `json:"betRemark"`
	VendorTransID   string    `json:"vendorTransId"`
	GameGroup       string    `json:"gameGroup"`
	Voucher         []Voucher `json:"voucher"`
}

type PlaceBetResp struct {
	Status       string `json:"status"`
	RefID        string `json:"refId"`        // echo from request
	LicenseeTxID string `json:"licenseeTxId"` // your own transaction id
}

// ============================================================
// 3. ConfirmBet  (response: BalanceResp)
// ============================================================

type ConfirmBetTxn struct {
	RefID         string  `json:"refId"`
	TxID          int64   `json:"txId"`
	LicenseeTxID  string  `json:"licenseeTxId"`
	Odds          float64 `json:"odds"`
	OddsType      int     `json:"oddsType"`
	ActualAmount  float64 `json:"actualAmount"`
	IsOddsChanged bool    `json:"isOddsChanged"`
	CreditAmount  float64 `json:"creditAmount"`
	DebitAmount   float64 `json:"debitAmount"`
	WinlostDate   string  `json:"winlostDate"`
}

type ConfirmBetMessage struct {
	Action          string          `json:"action"`
	OperationID     string          `json:"operationId"`
	UserID          string          `json:"userId"`
	UpdateTime      string          `json:"updateTime"`
	TransactionTime string          `json:"transactionTime"`
	Txns            []ConfirmBetTxn `json:"txns"`
}

// ============================================================
// 4. CancelBet  (response: BalanceResp)
// ============================================================

type CancelBetTxn struct {
	RefID        string  `json:"refId"`
	CreditAmount float64 `json:"creditAmount"`
	DebitAmount  float64 `json:"debitAmount"`
}

type CancelBetMessage struct {
	Action       string         `json:"action"`
	OperationID  string         `json:"operationId"`
	UserID       string         `json:"userId"`
	UpdateTime   string         `json:"updateTime"`
	ErrorMessage string         `json:"errorMessage"` // see Appendix 10
	Txns         []CancelBetTxn `json:"txns"`
}

// ============================================================
// 5. Settle  (response: StatusResp)
//    Note: one request can contain tickets for MANY different players.
// ============================================================

type SettleTxn struct {
	UserID         string   `json:"userId"`
	RefID          string   `json:"refId"`
	TxID           int64    `json:"txId"`
	UpdateTime     string   `json:"updateTime"`
	WinlostDate    string   `json:"winlostDate"`
	Status         string   `json:"status"` // half won/half lose/won/lose/draw/void/refund/reject
	Payout         float64  `json:"payout"`
	CreditAmount   float64  `json:"creditAmount"`
	DebitAmount    float64  `json:"debitAmount"`
	ExtraStatus    string   `json:"extraStatus"`
	SettlementTime string   `json:"settlementTime"` // may be null for reject/void; has no timezone offset
	Odds           *float64 `json:"odds,omitempty"` // only for bettype 468, 469

	// Resettle only.
	ExtraInfo ResettleExtraInfo `json:"extraInfo"`
}

type SettleMessage struct {
	Action      string      `json:"action"`
	OperationID string      `json:"operationId"`
	Txns        []SettleTxn `json:"txns"`
}

// ============================================================
// 6. Resettle  (response: StatusResp)
// ============================================================

type ResettleExtraInfo struct {
	IsOnlyWinlostDateChanged bool `json:"isOnlyWinlostDateChanged"`
}

type ResettleTxn struct {
	UserID         string            `json:"userId"`
	RefID          string            `json:"refId"`
	TxID           int64             `json:"txId"`
	UpdateTime     string            `json:"updateTime"`
	WinlostDate    string            `json:"winlostDate"`
	Status         string            `json:"status"`
	Payout         float64           `json:"payout"`
	CreditAmount   float64           `json:"creditAmount"`
	DebitAmount    float64           `json:"debitAmount"`
	ExtraStatus    string            `json:"extraStatus"`
	ExtraInfo      ResettleExtraInfo `json:"extraInfo"`
	SettlementTime string            `json:"settlementTime"`
	Odds           *float64          `json:"odds,omitempty"`
}

type ResettleMessage struct {
	Action      string        `json:"action"`
	OperationID string        `json:"operationId"`
	Txns        []ResettleTxn `json:"txns"`
}

// ============================================================
// 7. Unsettle  (response: StatusResp)
// ============================================================

type UnsettleTxn struct {
	UserID       string  `json:"userId"`
	RefID        string  `json:"refId"`
	TxID         int64   `json:"txId"`
	UpdateTime   string  `json:"updateTime"`
	CreditAmount float64 `json:"creditAmount"`
	DebitAmount  float64 `json:"debitAmount"`
	ExtraStatus  string  `json:"extraStatus"`
}

type UnsettleMessage struct {
	Action      string        `json:"action"`
	OperationID string        `json:"operationId"`
	Txns        []UnsettleTxn `json:"txns"`
}

// ============================================================
// 8. PlaceBetParlay
// ============================================================

// ParlayDetail is polymorphic:
//   - parlayType "SingleBet_ViaLucky": only MatchID is set
//   - everything else: Type/Name/BetCount/Stake (and Odds for Parlay_Mix / Bet builder+)
type ParlayDetail struct {
	MatchID  int64    `json:"matchId,omitempty"`
	Type     int      `json:"type"` // Appendix 9: Combo Type
	Name     string   `json:"name"`
	BetCount int      `json:"betCount"`
	Stake    float64  `json:"stake"`
	Odds     *float64 `json:"odds,omitempty"`
}

type ParlayCombo struct {
	RefID        string         `json:"refId"`
	ParlayType   string         `json:"parlayType"` // Parlay_Mix, Parlay_System, Parlay_Lucky, SingleBet_ViaLucky, Bet builder+
	BetAmount    float64        `json:"betAmount"`
	CreditAmount float64        `json:"creditAmount"`
	DebitAmount  float64        `json:"debitAmount"`
	Detail       []ParlayDetail `json:"detail"`
}

type ParlayTicketDetail struct {
	MatchID         int64   `json:"matchId"`
	HomeID          int64   `json:"homeId"`
	AwayID          int64   `json:"awayId"`
	HomeName        string  `json:"homeName"`
	AwayName        string  `json:"awayName"`
	KickOffTime     string  `json:"kickOffTime"`
	SportType       int     `json:"sportType"`
	SportTypeName   string  `json:"sportTypeName"`
	BetType         int     `json:"betType"`
	BetTypeName     string  `json:"betTypeName"`
	OddsID          int64   `json:"oddsId"`
	Odds            float64 `json:"odds"` // Bet builder+: combined odds only on last selection of a match, others are 1
	OddsType        int     `json:"oddsType"`
	BetChoice       string  `json:"betChoice"`
	BetChoiceEn     string  `json:"betChoice_en"`
	LeagueID        int64   `json:"leagueId"`
	LeagueName      string  `json:"leagueName"`
	IsLive          bool    `json:"isLive"`
	Point           string  `json:"point"`
	Point2          string  `json:"point2"`
	BetTeam         string  `json:"betTeam"`
	HomeScore       int     `json:"homeScore"`
	AwayScore       int     `json:"awayScore"`
	BAStatus        bool    `json:"baStatus"`
	Excluding       string  `json:"excluding"`
	LeagueNameEn    string  `json:"leagueName_en"`
	SportTypeNameEn string  `json:"sportTypeName_en"`
	HomeNameEn      string  `json:"homeName_en"`
	AwayNameEn      string  `json:"awayName_en"`
	BetTypeNameEn   string  `json:"betTypeName_en"`
	MatchDateTime   string  `json:"matchDateTime"`
	BetRemark       string  `json:"betRemark"`
}

type PlaceBetParlayMessage struct {
	Action         string               `json:"action"`
	OperationID    string               `json:"operationId"`
	UserID         string               `json:"userId"`
	Currency       int                  `json:"currency"`
	BetTime        string               `json:"betTime"`
	UpdateTime     string               `json:"updateTime"`
	TotalBetAmount float64              `json:"totalBetAmount"`
	IP             string               `json:"IP"`
	TsID           string               `json:"tsId"`
	BetFrom        string               `json:"betFrom"`
	CreditAmount   float64              `json:"creditAmount"`
	DebitAmount    float64              `json:"debitAmount"`
	VendorTransID  string               `json:"vendorTransId"`
	Txns           []ParlayCombo        `json:"txns"`
	TicketDetail   []ParlayTicketDetail `json:"ticketDetail"`
}

type TicketInfoMapping struct {
	RefID        string `json:"refId"`
	LicenseeTxID string `json:"licenseeTxId"`
}

// One entry per refId in the request's txns.
type PlaceBetParlayResp struct {
	Status string              `json:"status"`
	Txns   []TicketInfoMapping `json:"txns"`
}

// ============================================================
// 9. ConfirmBetParlay  (response: BalanceResp)
// ============================================================

type ConfirmParlayTxn struct {
	RefID         string   `json:"refId"`
	TxID          int64    `json:"txId"`
	LicenseeTxID  string   `json:"licenseeTxId"`
	ActualAmount  float64  `json:"actualAmount"`
	IsOddsChanged bool     `json:"isOddsChanged"`
	CreditAmount  float64  `json:"creditAmount"`
	DebitAmount   float64  `json:"debitAmount"`
	WinlostDate   string   `json:"winlostDate"`
	Odds          *float64 `json:"odds,omitempty"` // Parlay_Mix only
}

type ConfirmParlayTicketDetail struct {
	MatchID       int64   `json:"matchId"`
	SportType     int     `json:"sportType"`
	BetType       int     `json:"betType"`
	OddsID        int64   `json:"oddsId"`
	Odds          float64 `json:"odds"`
	OddsType      int     `json:"oddsType"`
	LeagueID      int64   `json:"leagueId"`
	IsLive        bool    `json:"isLive"`
	IsOddsChanged bool    `json:"isOddsChanged"`
}

type ConfirmBetParlayMessage struct {
	Action          string                      `json:"action"`
	OperationID     string                      `json:"operationId"`
	UserID          string                      `json:"userId"`
	UpdateTime      string                      `json:"updateTime"`
	CreditAmount    float64                     `json:"creditAmount"`
	DebitAmount     float64                     `json:"debitAmount"`
	TransactionTime string                      `json:"transactionTime"`
	Txns            []ConfirmParlayTxn          `json:"txns"`
	TicketDetail    []ConfirmParlayTicketDetail `json:"ticketDetail"`
}

// ============================================================
// 10. AdjustBalance  (response: StatusResp)
// ============================================================

type BalanceInfo struct {
	CreditAmount float64 `json:"creditAmount"`
	DebitAmount  float64 `json:"debitAmount"`
}

type AdjustBalanceMessage struct {
	Action      string      `json:"action"`
	Time        string      `json:"time"`
	UserID      string      `json:"userId"`
	Currency    int         `json:"currency"`
	TxID        int64       `json:"txId"`
	RefNo       int64       `json:"refNo"` // only present for bettype 17007
	RefID       string      `json:"refId"`
	OperationID string      `json:"operationId"`
	BetType     int         `json:"betType"` // 17003, 17006, 17007, 17008, 17011-17015
	BetTypeName string      `json:"betTypeName"`
	WinlostDate string      `json:"winlostDate"`
	BalanceInfo BalanceInfo `json:"balanceInfo"`
}

// tofix
type ConfirmBet3rdResp struct {
}

type SettleEntResp struct {
	Status string `json:"status"`
}

type CancelBetEntResp struct {
	Status string `json:"status"`
}

type PlaceBet3rdExtra struct {
	GameNo      int    `json:"gameNo"`
	Range       int    `json:"range,omitempty"`
	GameBetType string `json:"gameBetType"`
}

type PlaceBet3rdTicket struct {
	RefID        string            `json:"refId"`
	BetChoiceEn  string            `json:"betChoice_en"`
	Odds         float64           `json:"odds"`
	OddsType     int               `json:"oddsType"`
	BetAmount    float64           `json:"betAmount"`
	ActualAmount float64           `json:"actualAmount"`
	Extra        *PlaceBet3rdExtra `json:"extra,omitempty"` // optional
	CreditAmount float64           `json:"creditAmount"`
	DebitAmount  float64           `json:"debitAmount"`
}

type PlaceBet3rdMessage struct {
	Action        string              `json:"action"`
	OperationID   string              `json:"operationId"`
	UserID        string              `json:"userId"`
	Currency      int                 `json:"currency"`
	ProductID     int                 `json:"productId"` // sport type
	GameID        int                 `json:"gameId"`    // bet type
	TicketList    []PlaceBet3rdTicket `json:"ticketList"`
	BetTime       string              `json:"betTime"`
	IP            string              `json:"IP"` // IPv4 or IPv6
	TsID          string              `json:"tsId"`
	ProductNameEn string              `json:"productName_en"`
	GameNameEn    string              `json:"gameName_en"`
	BetFrom       string              `json:"betFrom"`
	CreditAmount  float64             `json:"creditAmount"`
	DebitAmount   float64             `json:"debitAmount"`
}

// Success response. Failures use StatusResp.
type PlaceBet3rdResp struct {
	Status  string              `json:"status"`
	Txns    []TicketInfoMapping `json:"txns"` // one per refId in ticketList
	Balance float64             `json:"balance"`
}

// ============================================================
// 11. ConfirmBet3rd  (response: BalanceResp)
// ============================================================

type ConfirmBet3rdTxn struct {
	RefID        string  `json:"refId"`
	TxID         int64   `json:"txId"`
	LicenseeTxID string  `json:"licenseeTxId"`
	CreditAmount float64 `json:"creditAmount"`
	DebitAmount  float64 `json:"debitAmount"`
	WinlostDate  string  `json:"winlostDate"`
}

type ConfirmBet3rdMessage struct {
	Action          string             `json:"action"`
	UserID          string             `json:"userId"`
	OperationID     string             `json:"operationId"`
	UpdateTime      string             `json:"updateTime"`
	TransactionTime string             `json:"transactionTime"`
	CreditAmount    float64            `json:"creditAmount"`
	DebitAmount     float64            `json:"debitAmount"`
	Txns            []ConfirmBet3rdTxn `json:"txns"`
}

// ============================================================
// 12. PlaceBetEnt  (Vgaming 171). Note: no operationId and no tsId.
// ============================================================

type PlaceBetEntExtra struct {
	GameNo int `json:"gameNo,omitempty"`
	Range  int `json:"range,omitempty"`
}

type PlaceBetEntTicket struct {
	// Several PlaceBetEnt requests can carry the SAME refId: they are all bets on the same ticket.
	RefID       string            `json:"refId"`
	BetChoiceEn string            `json:"betChoice_en"`
	Stake       float64           `json:"stake"`       // 0 = Free Spin / Free Bet
	ActualStake float64           `json:"actualStake"` // amount to deduct; 0 = Free Spin / Free Bet
	Extra       *PlaceBetEntExtra `json:"extra,omitempty"`
}

type PlaceBetEntMessage struct {
	Action        string              `json:"action"`
	UserID        string              `json:"userId"`
	Currency      int                 `json:"currency"`
	ProductID     int                 `json:"productId"` // sport type
	GameID        int                 `json:"gameId"`    // bet type
	TicketList    []PlaceBetEntTicket `json:"ticketList"`
	IP            string              `json:"IP"`
	ProductNameEn string              `json:"productName_en"`
	GameNameEn    string              `json:"gameName_en"`
	BetFrom       string              `json:"betFrom"`
	RoundID       string              `json:"roundId"`
	BetTime       string              `json:"betTime"`
	CreditAmount  float64             `json:"creditAmount"`
	DebitAmount   float64             `json:"debitAmount"`
}

// Success response. Failures use StatusResp.
type PlaceBetEntResp struct {
	UserID     string              `json:"userId"`
	Balance    float64             `json:"balance"`
	TicketList []TicketInfoMapping `json:"ticketList"`
	Status     string              `json:"status"`
	Msg        string              `json:"msg,omitempty"` // the doc's sample returns "Success"
}

// ============================================================
// 13. SettleEnt  (Vgaming 171). Response: StatusResp.
// ============================================================

// The doc's field table says "winlostDate" but its example sends "winLostDate".
// encoding/json matches field names case-insensitively, so this tag accepts both.
type SettleEntMessage struct {
	Action        string  `json:"action"`
	UserID        string  `json:"userId"`
	RefID         string  `json:"refId"`
	Status        string  `json:"status"` // won / lose / draw (the sample sends "Lose")
	ActualStake   float64 `json:"actualStake"`
	Stake         float64 `json:"stake"`
	NetStake      float64 `json:"netStake"` // valid amount from game client; use it for bonus/rebate
	WinlostDate   string  `json:"winlostDate"`
	CreditAmount  float64 `json:"creditAmount"`
	DebitAmount   float64 `json:"debitAmount"`
	WinlostAmount float64 `json:"winlostAmount"` // final win/lose, excluding the stake
	TxIDs         []int64 `json:"txIds"`         // only 1 txId per request for Vgaming
}

// ============================================================
// 14. CancelBetEnt  (Vgaming 171). Response: StatusResp.
//     Cancels the whole round, not a specific bet.
// ============================================================

type CancelBetEntMessage struct {
	Action        string  `json:"action"`
	UserID        string  `json:"userId"`
	RefID         string  `json:"refId"`
	TxIDs         []int64 `json:"txIds"`
	WinlostDate   string  `json:"winlostDate"` // sample sends "winLostDate"; matched case-insensitively
	ActualStake   float64 `json:"actualStake"`
	WinlostAmount float64 `json:"winlostAmount"` // excluding the stake
	CreditAmount  float64 `json:"creditAmount"`
	DebitAmount   float64 `json:"debitAmount"`
}

// ============================================================
// 15. GetTicketInfo  (Vgaming 171)
// ============================================================

type GetTicketInfoMessage struct {
	Action string `json:"action"`
	UserID string `json:"userId"`
	RefID  string `json:"refId"`
}

// Success response. Failures use StatusResp.
// TicketStatus: use the TicketStatus* constants.
// While the ticket is running, WinlostAmount must be 0.
type GetTicketInfoResp struct {
	Status        string  `json:"status"`
	Msg           string  `json:"msg,omitempty"` // the doc's sample returns "Success"
	TicketStatus  string  `json:"ticketStatus"`
	ActualStake   float64 `json:"actualStake"`
	WinlostAmount float64 `json:"winlostAmount"` // excluding the stake
}
