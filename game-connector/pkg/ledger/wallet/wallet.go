// Package wallet is the gateway's client for the wallet/order service: balance and order calls.
//
// Amounts are integer minor units (yuan x 10000, see internal/util/money). Business failures
// the service reports inside a successful reply (code != SUCCESS) come back as *BizError so
// callers can branch on the code, e.g. insufficient balance.
//
// TODO(order-service): the client is a stub. The gateway used to call game-vendor-service through a copy of its
// proto; that copy is gone because each service now imports the RPC package of the service it calls. When the v2
// order service (订单服) is handed over: import its RPC package, implement the Client methods on it (the old
// mapping is in git history, internal/ledger/wallet/wallet.go before this change), dial it in svc.NewServiceContext, and
// check that its codes still match codes.go. Until then every wallet call fails with ErrNotConnected, so no
// vendor callback, sweeper or balance lookup works.
package wallet

import (
	"context"
	"errors"
	"fmt"
)

// ErrNotConnected is returned by every Client call until the order service is wired in.
var ErrNotConnected = errors.New("wallet: order service not connected yet (TODO)")

// ErrInvalidOrderStatus is wrapped by the BizError for INVALID_ORDER_STATUS, which callers
// treat as "already settled" (legacy behavior).
var ErrInvalidOrderStatus = errors.New("invalid order status")

// BizError is a business-level failure reported by the wallet service.
type BizError struct {
	Op   string
	Code Code
	Msg  string
}

func (e *BizError) Error() string {
	return fmt.Sprintf("%s business error: code=%d, msg=%s", e.Op, e.Code, e.Msg)
}

func (e *BizError) Is(target error) bool {
	return target == ErrInvalidOrderStatus && e.Code == Code_INVALID_ORDER_STATUS
}

// Client is the wallet client. TODO(order-service): see the package comment.
type Client struct{}

func New() *Client { return &Client{} }

func notConnected(op string) error { return fmt.Errorf("%s: %w", op, ErrNotConnected) }

// Balance returns the player's balance. A non-success code is not an error: it is returned for the caller to
// inspect (legacy BalanceV1).
func (c *Client) Balance(context.Context, string, int64, string) (*BalanceResult, error) {
	return nil, notConnected("balance")
}

// Create opens a bet order.
func (c *Client) Create(context.Context, CreateReq) (*CreateResult, error) {
	return nil, notConnected("create order")
}

// Settle pays out an order. OrderID may be 0 when the internal id is unknown.
func (c *Client) Settle(context.Context, SettleReq) (*SettleResult, error) {
	return nil, notConnected("settle order")
}

// ConfirmValid records the valid (turnover) amount of a settled order.
func (c *Client) ConfirmValid(context.Context, ConfirmValidReq) error {
	return notConnected("confirm valid")
}

// Cancel cancels an open order and refunds Refund. Any non-success code is an error (an unknown or already
// cancelled order comes back that way).
func (c *Client) Cancel(context.Context, CancelReq) (*CancelResult, error) {
	return nil, notConnected("cancel order")
}

// Resettle ADDS SettleAmount to a settled order's payout: positive pays more, negative takes money back, 0 changes nothing
// (game-vendor-service resettle.go: delta = SettleAmount). To set an absolute payout, roll the order back and settle it again.
func (c *Client) Resettle(context.Context, ResettleReq) (*ResettleResult, error) {
	return nil, notConnected("resettle order")
}

// Rollback undoes a completed order. Amount is the money to take back; Category is passed through as it is.
func (c *Client) Rollback(context.Context, RollbackReq) (*RollbackResult, error) {
	return nil, notConnected("rollback order")
}

// AppendBet adds Extra to an order that is still open: the stake grows and the player is debited.
func (c *Client) AppendBet(context.Context, AppendReq) (*AppendResult, error) {
	return nil, notConnected("append bet")
}

type BalanceResult struct {
	Code     Code
	Msg      string
	Currency string
	Balance  int64
}

type CreateReq struct {
	VenCode, GameKey, OrderKey, RoundKey, Currency string
	UserID, Amount, OrderAt                        int64
}

type CreateResult struct {
	OrderID, Balance int64
}

type SettleReq struct {
	VenCode, GameKey, OrderKey, Currency string
	UserID, SettleAmount, ValidAmount    int64
	OrderAt, SettleAt, OrderID           int64
	UpdateValidAmount                    bool
}

type SettleResult struct {
	OrderID, Balance int64
}

type ConfirmValidReq struct {
	VenCode, GameKey, OrderKey   string
	UserID, OrderID, ValidAmount int64
}

type CancelReq struct {
	VenCode, GameKey, OrderKey, Currency string
	UserID, Refund, OrderAt, CancelAt    int64
	OrderID                              int64
}

type CancelResult struct {
	OrderID, Balance int64
}

type ResettleReq struct {
	VenCode, GameKey, OrderKey, Currency                          string
	UserID, SettleAmount, ValidAmount, OrderAt, SettleAt, OrderID int64
}

type ResettleResult struct {
	OrderID, Balance int64
}

type RollbackReq struct {
	VenCode, GameKey, OrderKey, Currency  string
	UserID, Category, Amount, At, OrderID int64
}

type RollbackResult struct {
	OrderID, Balance int64
}

type AppendReq struct {
	VenCode, GameKey, RoundKey, OrderKey, Currency string
	UserID, Category, Extra, At, OrderID           int64
}

type AppendResult struct {
	OrderID, Balance, TotalBet int64
}
