package im

import (
	"encoding/json"
	"strconv"
	"strings"
)

// flexFloat accepts either a JSON number (1, 99.0) or a quoted numeric string ("99.00").
// IM's spec samples quote BetAmount; the live aggregator sends it unquoted.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

// IMOne Operator Wallet API response codes (spec §1.3 + per-endpoint tables).
const (
	codeOK           = 0
	codeInvalidArg   = 612
	codeSystemFail   = 999
	codePlayerNoExst = 504
	codePlayerInact  = 542
	codeInsufficient = 510 // PlaceBet
	codeInsuffFund   = 512 // GetApproval
	codeInvalidToken = 531
	codeRefNotFound  = 545 // Settle / Refund
)

// ─────────────────────────────────────────────────────────
// GetBalance — POST /im/GetBalance
// ─────────────────────────────────────────────────────────

type getBalanceReq struct {
	ProductWallet string `json:"ProductWallet"`
	PlayerId      string `json:"PlayerId"`
	Currency      string `json:"Currency"`
}

// balanceRsp is GetBalance / GetApproval's response. Balance is a 4-decimal string per spec
// ("return the exact balance up to 4 decimals, do not round").
type balanceRsp struct {
	Code     int    `json:"Code"`
	Message  string `json:"Message"`
	PlayerID string `json:"PlayerID,omitempty"`
	Currency string `json:"Currency,omitempty"`
	Balance  string `json:"Balance,omitempty"`
}

// ─────────────────────────────────────────────────────────
// PlaceBet — POST /im/PlaceBet
// ─────────────────────────────────────────────────────────

type placeBetReq struct {
	ProductWallet string        `json:"ProductWallet"`
	SessionToken  string        `json:"SessionToken"`
	Transactions  []placeBetTxn `json:"Transactions"`
}

type placeBetTxn struct {
	PlayerId         string  `json:"PlayerId"`
	ProviderPlayerId string  `json:"ProviderPlayerId"`
	Provider         string  `json:"Provider"`
	GameId           string  `json:"GameId"`
	GameName         string  `json:"GameName"`
	RoundId          string  `json:"RoundId"`
	GameNo           string  `json:"GameNo"`
	BetId            string  `json:"BetId"`
	TransactionId    string  `json:"TransactionId"`
	Type             string  `json:"Type"`
	Currency         string  `json:"Currency"`
	Amount           float64 `json:"Amount"`
	Platform         string  `json:"Platform"`
	TimeStamp        string  `json:"TimeStamp"`
}

// roundKey returns the vendor round identifier — RoundId (LD/Slot) or GameNo (Lottery/Racing),
// whichever the product populated; falls back to the bet's own TransactionId.
func (t placeBetTxn) roundKey() string {
	switch {
	case t.RoundId != "":
		return t.RoundId
	case t.GameNo != "":
		return t.GameNo
	default:
		return t.TransactionId
	}
}

// ─────────────────────────────────────────────────────────
// SettleBet — POST /im/SettleBet
// ─────────────────────────────────────────────────────────

type settleBetReq struct {
	ProductWallet string         `json:"ProductWallet"`
	Transactions  []settleBetTxn `json:"Transactions"`
}

type settleBetTxn struct {
	PlayerId         string          `json:"PlayerId"`
	Provider         string          `json:"Provider"`
	GameId           string          `json:"GameId"`
	RoundId          string          `json:"RoundId"`
	GameNo           string          `json:"GameNo"`
	BetId            string          `json:"BetId"`
	TransactionId    string          `json:"TransactionId"`
	RefTransactionId json.RawMessage `json:"RefTransactionId"` // array OR bare string, product-dependent
	Type             string          `json:"Type"`
	Currency         string          `json:"Currency"`
	Amount           float64         `json:"Amount"` // gross credit (>=0) for LD/Slot/Lottery/Racing; +/- for Sportsbook/ESports
	TimeStamp        string          `json:"TimeStamp"`
}

// refs decodes RefTransactionId whether IM sent ["a","b"] or "a".
func (t settleBetTxn) refs() []string {
	return decodeRefs(t.RefTransactionId)
}

// ─────────────────────────────────────────────────────────
// Refund/Cancel — POST /im/Refund
// ─────────────────────────────────────────────────────────

type refundReq struct {
	Transactions []refundTxn `json:"Transactions"`
}

type refundTxn struct {
	TransactionId    string `json:"TransactionId"`
	RefTransactionId string `json:"RefTransactionId"` // placed TransactionId, or RoundId when TransactionType == "Cancel"
	TransactionType  string `json:"TransactionType"`
	PlayerId         string `json:"PlayerId"`
	ProviderPlayerId string `json:"ProviderPlayerId"`
	Provider         string `json:"Provider"`
	TimeStamp        string `json:"TimeStamp"`
}

// ─────────────────────────────────────────────────────────
// Free Round (record-only) — POST /im/FreeRoundPlaceBet, /im/FreeRoundWinResult
// ─────────────────────────────────────────────────────────

type freeRoundReq struct {
	ProductWallet string           `json:"ProductWallet"`
	SessionToken  string           `json:"SessionToken"`
	Transactions  []map[string]any `json:"Transactions"`
}

// ─────────────────────────────────────────────────────────
// FreezeWithdrawal (ack-only, IM ESports) — POST /im/FreezeWithdrawal
// ─────────────────────────────────────────────────────────

type freezeReq struct {
	ProductWallet  string   `json:"ProductWallet"`
	ActionId       int      `json:"ActionId"`
	Type           string   `json:"Type"`
	MemberCodeList []string `json:"MemberCodeList"`
}

// ─────────────────────────────────────────────────────────
// GetApproval — POST /im/GetApproval (IM ESports 401)
// ─────────────────────────────────────────────────────────

type getApprovalReq struct {
	ProductWallet string    `json:"ProductWallet"`
	PlayerId      string    `json:"PlayerId"`
	Currency      string    `json:"Currency"`
	BetAmount     flexFloat `json:"BetAmount"` // spec quotes it ("99.00"); live sends a bare number
	SessionToken  string    `json:"SessionToken"`
}

// ─────────────────────────────────────────────────────────
// Batch response shapes (PlaceBet / SettleBet / Refund)
// ─────────────────────────────────────────────────────────

type batchRsp struct {
	Code    int       `json:"Code"`
	Message string    `json:"Message"`
	Results []itemRsp `json:"Results,omitempty"`
}

type itemRsp struct {
	Code                  int     `json:"Code"`
	Message               string  `json:"Message"`
	OperatorTransactionId string  `json:"OperatorTransactionId,omitempty"`
	TransactionId         string  `json:"TransactionId"`
	Balance               float64 `json:"Balance"`
}

// ackRsp is the shape for the record-only endpoints.
type ackRsp struct {
	Code    int    `json:"Code"`
	Message string `json:"Message"`
}

// decodeRefs parses RefTransactionId that may arrive as a JSON array or a bare JSON string.
func decodeRefs(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil && s != "" {
		return []string{s}
	}
	return nil
}
