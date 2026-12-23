// Package walletflow is the shared wallet sequence behind every vendor callback: resolve the
// vendor game, agree a currency, then balance / bet / settle / confirm-valid against
// game-vendor-service, with the player lock and order bookkeeping around it.
//
// A vendor callback supplies only what is vendor specific (its request shape, amount scale, and
// response body); everything here is the same for all of them. It ports the legacy
// internal/service/wallet functions BalanceV1, CreateOrder, SettleOrder and ConfirmValid.
//
// Amounts at this level are yuan (float64), like the legacy API; they are converted to integer
// minor units (internal/util/money) at the gRPC boundary.
package walletflow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"

	"github.com/zeromicro/go-zero/core/logx"
)

// The sockets below are defined here, where they are used. The real implementations are
// *wallet.Client, *orders.Store, *catalog.Catalog and *lock.Locker; tests use fakes.

type Wallet interface {
	Balance(ctx context.Context, venCode string, userID int64, currency string) (*wallet.BalanceResult, error)
	Create(ctx context.Context, q wallet.CreateReq) (*wallet.CreateResult, error)
	Settle(ctx context.Context, q wallet.SettleReq) (*wallet.SettleResult, error)
	ConfirmValid(ctx context.Context, q wallet.ConfirmValidReq) error
	Cancel(ctx context.Context, q wallet.CancelReq) (*wallet.CancelResult, error)
	Resettle(ctx context.Context, q wallet.ResettleReq) (*wallet.ResettleResult, error)
	Rollback(ctx context.Context, q wallet.RollbackReq) (*wallet.RollbackResult, error)
	AppendBet(ctx context.Context, q wallet.AppendReq) (*wallet.AppendResult, error)
}

type Orders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
	Failed(ctx context.Context, o *orders.Info, req any, reason string)
	// Add puts a bare record in the player order list (a placeholder for something we never saw).
	Add(ctx context.Context, o *orders.Info) error
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
	LastByRoundID(ctx context.Context, username, roundID string) (*orders.Info, error)
	// FirstByRoundID is the round's earliest record; OpenBets are its bets nobody has settled yet, oldest first.
	FirstByRoundID(ctx context.Context, username, roundID string) (*orders.Info, error)
	OpenBets(ctx context.Context, username, roundID string) ([]*orders.Info, error)
	// List is the player's cached orders, newest first.
	List(ctx context.Context, username string) ([]*orders.Info, error)
	// Marker is ByTransID without the audit-table fallback; Remove drops a record from the player list; Update rewrites
	// one in place; RoundBets are the round's bet records, oldest first.
	Marker(ctx context.Context, username, transID string) (*orders.Info, error)
	Remove(ctx context.Context, username, transID string) error
	Update(ctx context.Context, o *orders.Info) error
	RoundBets(ctx context.Context, username, roundID string) ([]*orders.Info, error)
	SetIntID(ctx context.Context, username, orderKey string, id int64) error
	IntID(ctx context.Context, username, orderKey string) int64
}

type Catalog interface {
	VendorOfGame(ctx context.Context, venKey, parentVenCode string) (vendorCode string, err error)
}

type Locker interface {
	// LockUser waits for the player's wallet lock and returns the function that releases it.
	LockUser(ctx context.Context, userID int64) (unlock func(), err error)
}

// Currencies answers the two questions the currency rules need. The player's wallet currency
// comes from the login cache / database; the vendor's from its t_vendor_config settings.
type Currencies interface {
	UserCurrency(ctx context.Context, userID int64) string
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Flow struct {
	w   Wallet
	o   Orders
	c   Catalog
	l   Locker
	cur Currencies
	now func() time.Time
}

func New(w Wallet, o Orders, c Catalog, l Locker, cur Currencies) *Flow {
	return &Flow{w: w, o: o, c: c, l: l, cur: cur, now: time.Now}
}

// UserCurrency is the player's wallet currency as the login cache knows it ("" when unknown).
func (f *Flow) UserCurrency(ctx context.Context, username string) string {
	return currency.Normalize(f.cur.UserCurrency(ctx, ParseUsername(username)))
}

// Orders exposes the order store for the duplicate check and bookkeeping a callback does itself.
func (f *Flow) Orders() Orders { return f.o }

// ParseUsername turns the platform account name ("user7") into the numeric player id (7).
// It returns 0 for anything else.
func ParseUsername(username string) int64 {
	id, err := strconv.ParseInt(strings.TrimPrefix(username, "user"), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// WithUser runs fn while holding the player's wallet lock. Every wallet mutation must run
// inside it: the vendors retry and overlap, and the sweepers take the same lock.
func (f *Flow) WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error {
	unlock, err := f.l.LockUser(ctx, userID)
	if err != nil {
		return err
	}
	defer unlock()
	return fn(ctx)
}

// Currencies agrees the currency pair for a call (ports resolveCurrencies): the player's wallet
// currency is used internally, the vendor-facing one is echoed back to the vendor.
// With no known user currency it falls back to fallback for both; with no vendor currency
// configured the player's is used for both; an unsupported pair is an error.
func (f *Flow) Currencies(ctx context.Context, userID int64, venCode, fallback string) (userCcy, vendorCcy string, err error) {
	userCcy = currency.Normalize(f.cur.UserCurrency(ctx, userID))
	if userCcy == "" {
		fb := currency.Normalize(fallback)
		return fb, fb, nil
	}
	vc := f.cur.VendorCurrencies(ctx, venCode)
	if len(vc) == 0 {
		return userCcy, userCcy, nil
	}
	vendorCcy, err = currency.Resolve(vc, userCcy)
	if err != nil {
		return "", "", err
	}
	return userCcy, vendorCcy, nil
}

// Balance is the result of a balance, bet or settle: the player's balance in yuan, plus the
// vendor-facing currency.
type Balance struct {
	Yuan     float64
	Minor    int64
	Currency string
	Code     int32  // game-vendor-service status code (balance only)
	Msg      string // and message
	OrderID  int64  // internal order id (bet and settle only)
}

// BalanceOf asks game-vendor-service for the player's balance (ports BalanceV1). venCode "" means
// the legacy default TOP_BETBY. A non-success code is returned, not turned into an error.
func (f *Flow) BalanceOf(ctx context.Context, venCode, username, fallbackCcy string) (*Balance, error) {
	userID := ParseUsername(username)
	if userID == 0 {
		return nil, fmt.Errorf("invalid account: cannot resolve user_id from username=%q", username)
	}
	if venCode == "" {
		venCode = "TOP_BETBY"
	}
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, venCode, fallbackCcy)
	if err != nil {
		return nil, fmt.Errorf("balance query failed: %w", err)
	}
	r, err := f.w.Balance(ctx, venCode, userID, userCcy)
	if err != nil {
		return nil, fmt.Errorf("balance query failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, Code: int32(r.Code), Msg: r.Msg}, nil
}

type BetIn struct {
	VenCode  string // vendor code the callback belongs to, e.g. "XPG"
	Username string
	GameKey  string // the vendor's game key
	OrderKey string // the vendor's transaction / order id
	RoundNo  string
	Currency string  // fallback when the player's currency is unknown
	Amount   float64 // yuan, positive
	At       time.Time
}

// Bet opens a bet order (ports CreateOrder) and remembers game-vendor-service's order id.
func (f *Flow) Bet(ctx context.Context, in BetIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("order creation failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("order creation failed: %w", err)
	}
	at := in.At
	if at.IsZero() {
		at = f.now()
	}
	r, err := f.w.Create(ctx, wallet.CreateReq{
		VenCode: vendorCode, GameKey: in.GameKey, OrderKey: in.OrderKey, RoundKey: in.RoundNo,
		Currency: userCcy, UserID: userID, Amount: money.ToMinor(in.Amount), OrderAt: at.UnixMilli(),
	})
	if err != nil {
		return nil, fmt.Errorf("order creation failed: %w", err)
	}
	if r.OrderID > 0 {
		// Lets a settle in the same request find the order before the bookkeeping row exists.
		if err := f.o.SetIntID(ctx, in.Username, in.OrderKey, r.OrderID); err != nil {
			logx.WithContext(ctx).Errorf("[walletflow] SetIntID failed u=%s k=%s: %v", in.Username, in.OrderKey, err)
		}
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type SettleIn struct {
	VenCode     string
	Username    string
	GameKey     string
	OrderKey    string
	Currency    string
	Payout      float64 // yuan credited to the player (0 for a loss)
	Valid       float64 // valid turnover, yuan
	UpdateValid bool    // set only when the vendor sent a valid-bet value
}

// Settle pays out an order (ports SettleOrder). ErrInvalidOrderStatus (wrapped) means the order
// was already settled.
func (f *Flow) Settle(ctx context.Context, in SettleIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("order settlement failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("order settlement failed: %w", err)
	}
	now := f.now().UnixMilli()
	r, err := f.w.Settle(ctx, wallet.SettleReq{
		VenCode: vendorCode, GameKey: in.GameKey, OrderKey: in.OrderKey, Currency: userCcy, UserID: userID,
		SettleAmount: money.ToMinor(in.Payout), ValidAmount: money.ToMinor(in.Valid), UpdateValidAmount: in.UpdateValid,
		OrderAt: now, SettleAt: now, OrderID: f.o.IntID(ctx, in.Username, in.OrderKey),
	})
	if err != nil {
		return nil, fmt.Errorf("order settlement failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type ConfirmIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string
	OrderID  int64   // 0 = look it up from the order key
	Valid    float64 // yuan, may be 0
	// BetCap, when > 0, caps Valid at the stake. ponytail: the legacy code also looked the stake up
	// itself when no cap was given; callers here pass it explicitly instead.
	BetCap float64
}

// ConfirmValid records the platform-confirmed valid turnover on a settled order.
func (f *Flow) ConfirmValid(ctx context.Context, in ConfirmIn) error {
	orderID := in.OrderID
	if orderID == 0 {
		orderID = f.o.IntID(ctx, in.Username, in.OrderKey)
	}
	valid := in.Valid
	if in.BetCap > 0 && valid > in.BetCap {
		valid = in.BetCap
	}
	err := f.w.ConfirmValid(ctx, wallet.ConfirmValidReq{
		VenCode: in.VenCode, GameKey: in.GameKey, OrderKey: in.OrderKey, UserID: ParseUsername(in.Username),
		OrderID: orderID, ValidAmount: money.ToMinor(valid),
	})
	if err != nil {
		return fmt.Errorf("confirm valid failed: %w", err)
	}
	return nil
}

// IsInsufficientBalance reports whether err is game-vendor-service's "balance insufficient".
func IsInsufficientBalance(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be) && be.Code == wallet.Code_BALANCE_INSUFFICIENT
}

type CancelIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string
	Currency string  // fallback when the player's currency is unknown
	Refund   float64 // yuan returned to the player
}

// Cancel cancels an open order and refunds the stake (ports CancelOrder).
func (f *Flow) Cancel(ctx context.Context, in CancelIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("order cancellation failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("order cancellation failed: %w", err)
	}
	now := f.now().UnixMilli()
	r, err := f.w.Cancel(ctx, wallet.CancelReq{
		VenCode: vendorCode, GameKey: in.GameKey, OrderKey: in.OrderKey, Currency: userCcy, UserID: userID,
		Refund: money.ToMinor(in.Refund), OrderAt: now, CancelAt: now, OrderID: f.o.IntID(ctx, in.Username, in.OrderKey),
	})
	if err != nil {
		return nil, fmt.Errorf("order cancellation failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type ResettleIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string
	Currency string
	Payout   float64 // the new final payout in yuan, stake included; 0 voids the win
}

// Resettle sets an order's final payout again (ports ResettleOrder).
func (f *Flow) Resettle(ctx context.Context, in ResettleIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("resettle order failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("resettle order failed: %w", err)
	}
	now := f.now().UnixMilli()
	r, err := f.w.Resettle(ctx, wallet.ResettleReq{
		VenCode: vendorCode, GameKey: in.GameKey, OrderKey: in.OrderKey, Currency: userCcy, UserID: userID,
		SettleAmount: money.ToMinor(in.Payout), OrderAt: now, SettleAt: now, OrderID: f.o.IntID(ctx, in.Username, in.OrderKey),
	})
	if err != nil {
		return nil, fmt.Errorf("resettle order failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type RollbackIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string
	Currency string
	Category int64   // passed to the wallet service unchanged (TOP/BetBy use 8)
	Amount   float64 // yuan to take back
}

// Rollback undoes a completed order (ports RollbackOrder).
func (f *Flow) Rollback(ctx context.Context, in RollbackIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("rollback order failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("rollback order failed: %w", err)
	}
	r, err := f.w.Rollback(ctx, wallet.RollbackReq{
		VenCode: vendorCode, GameKey: in.GameKey, OrderKey: in.OrderKey, Currency: userCcy, UserID: userID,
		Category: in.Category, Amount: money.ToMinor(in.Amount), At: f.now().UnixMilli(), OrderID: f.o.IntID(ctx, in.Username, in.OrderKey),
	})
	if err != nil {
		return nil, fmt.Errorf("rollback order failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type AppendIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string // the order being grown (the first bet of the round)
	RoundNo  string
	Currency string
	Category int64
	Extra    float64 // yuan, positive
	At       time.Time
}

// Append adds money to an order that is still open (ports AppendBet).
func (f *Flow) Append(ctx context.Context, in AppendIn) (*Balance, error) {
	vendorCode, err := f.c.VendorOfGame(ctx, in.GameKey, in.VenCode)
	if err != nil {
		return nil, fmt.Errorf("append bet failed: %w", err)
	}
	userID := ParseUsername(in.Username)
	userCcy, vendorCcy, err := f.Currencies(ctx, userID, in.VenCode, in.Currency)
	if err != nil {
		return nil, fmt.Errorf("append bet failed: %w", err)
	}
	at := in.At
	if at.IsZero() {
		at = f.now()
	}
	r, err := f.w.AppendBet(ctx, wallet.AppendReq{
		VenCode: vendorCode, GameKey: in.GameKey, RoundKey: in.RoundNo, OrderKey: in.OrderKey, Currency: userCcy, UserID: userID,
		Category: in.Category, Extra: money.ToMinor(in.Extra), At: at.UnixMilli(), OrderID: f.o.IntID(ctx, in.Username, in.OrderKey),
	})
	if err != nil {
		return nil, fmt.Errorf("append bet failed: %w", err)
	}
	return &Balance{Yuan: money.ToYuan(r.Balance), Minor: r.Balance, Currency: vendorCcy, OrderID: r.OrderID}, nil
}

type DirectIn struct {
	VenCode  string
	Username string
	GameKey  string
	OrderKey string // the transaction id; it names the throwaway order
	RoundNo  string
	Currency string
	Amount   float64 // yuan, signed: positive credits the player, negative debits
}

// Direct moves money with no bet to settle against (ports DirectCredit): it opens an order and settles it
// at once. The wallet only pays out on settle and only debits on create, so a credit is a create of 0 plus
// a settle of the amount, and a debit is a create of the amount plus a settle of 0.
func (f *Flow) Direct(ctx context.Context, in DirectIn) (*Balance, error) {
	stake, payout := 0.0, in.Amount
	if in.Amount < 0 {
		stake, payout = -in.Amount, 0
	}
	if _, err := f.Bet(ctx, BetIn{VenCode: in.VenCode, Username: in.Username, GameKey: in.GameKey, OrderKey: in.OrderKey, RoundNo: in.RoundNo, Currency: in.Currency, Amount: stake}); err != nil {
		return nil, fmt.Errorf("direct credit failed (create): %w", err)
	}
	b, err := f.Settle(ctx, SettleIn{VenCode: in.VenCode, Username: in.Username, GameKey: in.GameKey, OrderKey: in.OrderKey, Currency: in.Currency, Payout: payout})
	if err != nil {
		return nil, fmt.Errorf("direct credit failed (settle): %w", err)
	}
	return b, nil
}
