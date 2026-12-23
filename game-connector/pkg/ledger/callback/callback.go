// Package callback (ledger) is the money sequence behind a wallet callback, written once:
//
//	FastDuplicate? -> BeforeLock -> Lock{ BeforeDuplicate -> Duplicate -> balance -> BeforeMoney ->
//	                                      wallet call -> audit row -> ConfirmValid -> AfterMoney }
//
// A vendor supplies an Event (its data, options and extra steps) and turns the Result into its own reply.
// Once the wallet call has succeeded the operation succeeds: later failures are alerted, never returned.
package callback

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"

	"github.com/zeromicro/go-zero/core/logx"
)

var (
	ErrNoPlayer     = errors.New("callback: no such player")
	ErrLock         = errors.New("callback: player lock failed")
	ErrNoBet        = errors.New("callback: no bet on record")
	ErrInsufficient = errors.New("callback: insufficient balance")
	ErrSettle       = errors.New("callback: settle failed after the bet") // Then only: the bet went through
)

// DupBalance says which balance a duplicate is answered with.
type DupBalance int

const (
	Stored DupBalance = iota // the vendor reads it from Result.Row
	Live                     // Result.After holds the balance now
)

// NoBetPolicy is what an operation does when BetKey names no record.
type NoBetPolicy int

const (
	NoBetError   NoBetPolicy = iota // ErrNoBet
	NoBetAck                        // succeed, move nothing, write nothing
	NoBetZeroBet                    // open a zero-stake order, then carry on
	NoBetDirect                     // move Amount without an order to settle against
)

// OnFail is what Then does when the settle fails after the bet.
type OnFail int

const (
	Keep      OnFail = iota // leave the bet open
	CancelBet               // refund the stake
)

// Event is one money operation of one vendor callback.
type Event struct {
	Vendor, Account string
	Key             string                                 // audit row and duplicate check; "" = no duplicate check
	OrderKey        string                                 // the wallet order
	BetKey          string                                 // the earlier record to find; "" = do not look
	Open            bool                                   // find the earlier record as the round's open bet (OpenBets of RoundID) instead of by BetKey; its TransId becomes OrderKey
	Find            func(ctx context.Context) *orders.Info // the vendor's own in-lock lookup of the earlier record (instead of BetKey/Open); its TransId becomes OrderKey
	Bet             *orders.Info                           // what BetKey, Open or Find found, for the hooks (read-only; Result.Bet has it too)
	RoundID         string                                 // audit row
	RoundNo         string                                 // wallet call
	GameKey         string
	Currency        string
	Amount          int64     // minor units (util/money: yuan x 10000), as are SettleValid and Valid
	SettleValid     *int64    // sent with the settle
	Valid           *int64    // ConfirmValid after the money call; nil = do not confirm
	ValidCap        int64     // caps Valid at this stake (ConfirmIn.BetCap); 0 = no cap
	Category        int64     // rollback / append
	At              time.Time // bet time
	Request         any       // stored with the audit row

	FastDuplicate   bool // also check for a duplicate before the lock
	DupBalance      DupBalance
	IsDuplicate     func(*orders.Info) bool                // nil = any record under Key
	Duplicate       func(ctx context.Context) *orders.Info // the vendor's own duplicate lookup (several keys, a status) instead of Key; IsDuplicate still applies
	Tolerate        bool                                   // a failed wallet call is not a failure here: logged at INFO, no failure row (the caller ignores the error)
	BalanceFirst    bool                                   // read the balance before the duplicate check
	ReadBalance     bool                                   // read the balance after the duplicate check
	CheckFunds      bool                                   // refuse when the balance is below Amount (reads the balance)
	BalanceOptional bool                                   // a failed balance read is not ErrNoPlayer
	NoBet           NoBetPolicy
	NoRow           bool                 // the wallet call is the whole record: no audit row is saved (Audit and Response still run)
	CancelZeroBet   bool                 // NoBetZeroBet only: when the money call after the zero-stake order fails, cancel that order (a failed cancel is logged)
	FailRow         bool                 // audit-only row when the wallet call fails
	FailKey         string               // that row's transaction id; "" = Key
	UndoFailKey     string               // the transaction id of the failure row when the Undo rollback fails; "" = FailKey
	FailRowUnless   func(err error) bool // wallet errors this returns true for get no failure row (the vendor answers them itself)
	BalanceCcy      string               // the currency the balance is read with when Currency is empty

	// Hooks. They get copies, so they cannot change what is checked or paid.
	BeforeLock      func(ctx context.Context, e Event) error
	BeforeDuplicate func(ctx context.Context, e Event, bal walletflow.Balance) error
	BeforeMoney     func(ctx context.Context, e Event, bal walletflow.Balance) (Fill, error)
	Audit           func(row *orders.Info, res Result) // shape the audit row
	Response        func(res Result) any               // the reply: stored in the audit row, returned in Result.Body
	AfterMoney      func(ctx context.Context, e Event, res Result)

	undo   *int64 // set by BeforeMoney through Fill.Undo
	strict bool   // Fill.UndoStrict
	skip   bool   // set by BeforeMoney through Fill.Skip
	wager  bool   // set by Wager
}

// Fill is what BeforeMoney may set; an empty field leaves the value as it was.
// Skip answers the call without moving money: no wallet call is made, the audit row is still written (shaped by Audit, with
// the balance as the balance after; it is read here when the event did not ask for it, and a failed read is ErrNoPlayer), and Response and AfterMoney still run. ConfirmValid does not.
//
// Amount replaces the event's Amount (for a total only known inside the lock). Undo takes that many minor units of an earlier
// payout back with a wallet rollback first (the same order key and currency); a rollback the wallet refuses as "not settled"
// is ignored, any other failure ends the call as a RollbackOrder failure.
type Fill struct {
	GameKey, RoundNo, RoundID, Currency string // RoundID is the audit row's (and failure row's) round
	Amount, Undo, SettleValid           *int64 // SettleValid replaces the event's SettleValid
	UndoStrict                          bool   // a refused rollback of the earlier payout ends the call too, "not settled" included
	Skip                                bool
}

// Result is what happened. Before and After are zero until read.
type Result struct {
	Before, After walletflow.Balance
	Duplicate     bool
	Row           *orders.Info // the record written, or the one that made this a duplicate
	Bet           *orders.Info // the record BetKey found
	Body          any          // what Response built
	ConfirmErr    error        // the ConfirmValid the event asked for failed (the operation itself succeeded); AfterMoney sees it
	WalletOrderID int64
}

type Processor struct {
	f     *walletflow.Flow
	newID func() string
}

func New(f *walletflow.Flow, newID func() string) *Processor { return &Processor{f: f, newID: newID} }

type kind struct {
	trans  string // audit row TransType
	status int
	call   string // wallet call name in a failure row
}

var (
	opBet      = kind{"bet", orders.StatusOpen, "CreateOrder"}
	opSettle   = kind{"settle", orders.StatusSettled, "SettleOrder"}
	opCancel   = kind{"cancel", orders.StatusCancelled, "CancelOrder"}
	opRollback = kind{"rollback", orders.StatusCancelled, "RollbackOrder"}
	opResettle = kind{"resettle", orders.StatusSettled, "ResettleOrder"}
	opAppend   = kind{"append", orders.StatusOpen, "AppendBet"}
	opDirect   = kind{"direct", orders.StatusSettled, "DirectCredit"}
	rowKind    = kind{"", 0, "AuditRow"}                     // Tx.Row: no wallet call; Audit sets the type and status
	opJoin     = kind{"bet", orders.StatusOpen, "AppendBet"} // a Wager that joins the round's open order
)

func (p *Processor) Bet(ctx context.Context, e Event) (Result, error) { return p.one(ctx, opBet, e) }

func (p *Processor) Settle(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opSettle, e)
}

func (p *Processor) Cancel(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opCancel, e)
}

func (p *Processor) Rollback(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opRollback, e)
}

func (p *Processor) Resettle(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opResettle, e)
}

func (p *Processor) Append(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opAppend, e)
}

// Wager puts a stake on a round: it is added to the round's open order when there is one (an Append of Amount, Category as
// given, onto the open order's own key; the row keeps Key and OrderKey and points at the open one through LastIntTransId),
// and opens a new order otherwise. Result.Bet is the open order that was joined. The row is a "bet" either way.
func (p *Processor) Wager(ctx context.Context, e Event) (Result, error) {
	e.wager = true
	return p.one(ctx, opBet, e)
}

// Direct moves a signed Amount with no bet: positive credits, negative debits.
func (p *Processor) Direct(ctx context.Context, e Event) (Result, error) {
	return p.one(ctx, opDirect, e)
}

func (p *Processor) one(ctx context.Context, k kind, e Event) (Result, error) {
	return p.guard(ctx, e, func(ctx context.Context, res Result) (Result, error) { return p.apply(ctx, k, e, res) })
}

// Run is for a sequence that branches inside the lock. The checks use e; fn moves money through tx.
func (p *Processor) Run(ctx context.Context, e Event, fn func(ctx context.Context, tx *Tx) (Result, error)) (Result, error) {
	return p.guard(ctx, e, func(ctx context.Context, res Result) (Result, error) { return fn(ctx, &Tx{p: p, base: res}) })
}

// Tx is the money operations inside Run: the lock is held and each writes its own audit row.
type Tx struct {
	p    *Processor
	base Result
}

// Before is the balance e's options read (zero when none asked for it).
func (t *Tx) Before() walletflow.Balance { return t.base.Before }

func (t *Tx) Bet(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opBet, e, t.base)
}

func (t *Tx) Settle(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opSettle, e, t.base)
}

func (t *Tx) Cancel(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opCancel, e, t.base)
}

func (t *Tx) Rollback(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opRollback, e, t.base)
}

func (t *Tx) Resettle(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opResettle, e, t.base)
}

func (t *Tx) Append(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opAppend, e, t.base)
}

func (t *Tx) Direct(ctx context.Context, e Event) (Result, error) {
	return t.p.apply(ctx, opDirect, e, t.base)
}

// Row writes an audit row with no wallet call: a marker, or a row the vendor wants at a particular point in the sequence.
// The row starts from e (Key, OrderKey, RoundID, GameKey, Currency, Amount) and has no type or status until Audit gives it
// one; Response and AfterMoney run as for any record.
func (t *Tx) Row(ctx context.Context, e Event) Result {
	after := t.base.Before
	return t.p.record(ctx, rowKind, e, t.base, &after)
}

// Confirm is ConfirmValid on its own, with its error: for a vendor whose next step depends on it. It does nothing when
// e.Valid is nil.
func (t *Tx) Confirm(ctx context.Context, e Event) error { return t.p.confirm(ctx, e) }

// Locked runs fn under the player's lock with no duplicate check, for a vendor that keeps its own state; ErrNoPlayer and
// ErrLock are the same as for the operations.
func (p *Processor) Locked(ctx context.Context, account string, fn func(ctx context.Context) error) error {
	userID := walletflow.ParseUsername(account)
	if userID == 0 {
		return ErrNoPlayer
	}
	var err error
	if lockErr := p.f.WithUser(ctx, userID, func(ctx context.Context) error { err = fn(ctx); return nil }); lockErr != nil {
		logx.WithContext(ctx).Errorf("[cb|u=%s] lock failed: %v", account, lockErr)
		return fmt.Errorf("%w: %w", ErrLock, lockErr)
	}
	return err
}

// Then places a bet and settles it under one lock and one duplicate check (bet.Key). The checks and options
// before the money come from bet; only the settle writes an audit row, shaped by settle's hooks.
func (p *Processor) Then(ctx context.Context, bet, settle Event, onFail OnFail) (Result, error) {
	return p.guard(ctx, bet, func(ctx context.Context, res Result) (Result, error) {
		if err := p.prepare(ctx, &bet, &res); err != nil {
			return res, err
		}
		if _, err := p.move(ctx, opBet, bet); err != nil {
			return res, p.failed(ctx, opBet, bet, err)
		}
		if settle.GameKey == "" {
			settle.GameKey = bet.GameKey
		}
		if settle.Currency == "" {
			settle.Currency = bet.Currency
		}
		after, err := p.move(ctx, opSettle, settle)
		if err != nil {
			if onFail == CancelBet {
				if _, cerr := p.move(ctx, opCancel, bet); cerr != nil {
					logx.WithContext(ctx).Errorf("%s cancel after a failed settle failed: %v", tag(bet), cerr)
					logx.Alert(tag(bet) + " bet taken, settle and cancel both failed")
				}
			}
			_ = p.failed(ctx, opSettle, settle, err) // log and failure row; a refused payout is never ErrInsufficient
			return res, settleError{err}
		}
		return p.record(ctx, opSettle, settle, res, after), nil
	})
}

// guard is everything up to and including the duplicate check.
func (p *Processor) guard(ctx context.Context, e Event, fn func(ctx context.Context, res Result) (Result, error)) (Result, error) {
	var res Result
	userID := walletflow.ParseUsername(e.Account)
	if userID == 0 {
		return res, ErrNoPlayer
	}
	if e.FastDuplicate {
		if o := p.duplicate(ctx, e); o != nil {
			return p.replay(ctx, e, res, o)
		}
	}
	if e.BeforeLock != nil {
		if err := e.BeforeLock(ctx, e); err != nil {
			return res, err
		}
	}
	var err error
	lockErr := p.f.WithUser(ctx, userID, func(ctx context.Context) error {
		if e.BalanceFirst {
			if err = p.balance(ctx, e, &res); err != nil {
				return nil
			}
		}
		if e.BeforeDuplicate != nil {
			if err = e.BeforeDuplicate(ctx, e, res.Before); err != nil {
				return nil
			}
		}
		if o := p.duplicate(ctx, e); o != nil {
			res, err = p.replay(ctx, e, res, o)
			return nil
		}
		res, err = fn(ctx, res)
		return nil
	})
	if lockErr != nil {
		logx.WithContext(ctx).Errorf("%s lock failed: %v", tag(e), lockErr)
		return res, fmt.Errorf("%w: %w", ErrLock, lockErr)
	}
	return res, err
}

func (p *Processor) duplicate(ctx context.Context, e Event) *orders.Info {
	var o *orders.Info
	switch {
	case e.Duplicate != nil:
		o = e.Duplicate(ctx)
	case e.Key == "":
		return nil
	default:
		o, _ = p.f.Orders().ByTransID(ctx, e.Account, e.Key)
	}
	if o == nil || (e.IsDuplicate != nil && !e.IsDuplicate(o)) {
		return nil
	}
	return o
}

func (p *Processor) replay(ctx context.Context, e Event, res Result, o *orders.Info) (Result, error) {
	res.Duplicate, res.Row = true, o
	if e.DupBalance == Live {
		b, err := p.f.BalanceOf(ctx, e.Vendor, e.Account, e.Currency)
		switch {
		case err == nil:
			res.After = *b
		case !e.BalanceOptional:
			return res, fmt.Errorf("%w: %w", ErrNoPlayer, err)
		}
	}
	return res, nil
}

func (p *Processor) balance(ctx context.Context, e Event, res *Result) error {
	ccy := e.Currency
	if ccy == "" {
		ccy = e.BalanceCcy
	}
	b, err := p.f.BalanceOf(ctx, e.Vendor, e.Account, ccy)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", tag(e), err)
		if e.BalanceOptional {
			return nil
		}
		return fmt.Errorf("%w: %w", ErrNoPlayer, err)
	}
	res.Before = *b
	return nil
}

// prepare is the balance, funds check and BeforeMoney step.
func (p *Processor) prepare(ctx context.Context, e *Event, res *Result) error {
	if !e.BalanceFirst && (e.ReadBalance || e.CheckFunds) {
		if err := p.balance(ctx, *e, res); err != nil {
			return err
		}
	}
	if e.CheckFunds && res.Before.Minor < e.Amount {
		return ErrInsufficient
	}
	if e.BeforeMoney == nil {
		return nil
	}
	fill, err := e.BeforeMoney(ctx, *e, res.Before)
	if err != nil {
		return err
	}
	if fill.GameKey != "" {
		e.GameKey = fill.GameKey
	}
	if fill.RoundNo != "" {
		e.RoundNo = fill.RoundNo
	}
	e.skip, e.undo, e.strict = fill.Skip, fill.Undo, fill.UndoStrict
	if fill.RoundID != "" {
		e.RoundID = fill.RoundID
	}
	if fill.SettleValid != nil {
		e.SettleValid = fill.SettleValid
	}
	if fill.Amount != nil {
		e.Amount = *fill.Amount
	}
	if fill.Currency != "" {
		e.Currency = fill.Currency
	}
	return nil
}

// apply is one operation after the duplicate check.
func (p *Processor) apply(ctx context.Context, k kind, e Event, res Result) (Result, error) {
	noBet := false
	if e.BetKey != "" || e.Open || e.Find != nil {
		if e.Find != nil {
			if res.Bet = e.Find(ctx); res.Bet != nil {
				e.OrderKey = res.Bet.TransId
			}
		} else if e.Open {
			if open, _ := p.f.Orders().OpenBets(ctx, e.Account, e.RoundID); len(open) > 0 {
				res.Bet, e.OrderKey = open[0], open[0].TransId
			}
		} else {
			res.Bet, _ = p.f.Orders().ByTransID(ctx, e.Account, e.BetKey)
		}
		e.Bet = res.Bet
		switch {
		case res.Bet != nil:
			if e.GameKey == "" {
				e.GameKey = res.Bet.GameKey
			}
			if e.RoundID == "" {
				e.RoundID = res.Bet.RoundID
			}
		case e.NoBet == NoBetError:
			return res, ErrNoBet
		case e.NoBet == NoBetAck:
			return res, nil
		default:
			noBet = true
		}
	}
	if err := p.prepare(ctx, &e, &res); err != nil {
		return res, err
	}
	if e.skip {
		if res.Before == (walletflow.Balance{}) {
			if err := p.balance(ctx, e, &res); err != nil {
				return res, err
			}
		}
		return p.record(ctx, k, e, res, &res.Before), nil
	}
	pay := e // what the wallet is asked; the audit row keeps e
	if e.wager {
		if open, _ := p.f.Orders().OpenBets(ctx, e.Account, e.RoundID); len(open) > 0 {
			res.Bet, pay.OrderKey, k = open[0], open[0].TransId, opJoin
		}
	}
	if e.undo != nil {
		undo := pay
		undo.Amount = *e.undo
		if _, err := p.move(ctx, opRollback, undo); err != nil && (e.strict || !notSettled(err)) {
			uf := e
			if e.UndoFailKey != "" {
				uf.FailKey = e.UndoFailKey
			}
			return res, p.failed(ctx, opRollback, uf, err)
		}
	}
	if noBet && e.NoBet == NoBetZeroBet {
		zero := e
		zero.Amount = 0
		if _, err := p.move(ctx, opBet, zero); err != nil {
			return res, p.failed(ctx, opBet, e, err)
		}
	}
	if noBet && e.NoBet == NoBetDirect {
		k = opDirect
	}
	after, err := p.move(ctx, k, pay)
	if err != nil {
		ferr := p.failed(ctx, k, e, err)
		if noBet && e.NoBet == NoBetZeroBet && e.CancelZeroBet {
			zero := pay
			zero.Amount = 0
			if _, cerr := p.move(ctx, opCancel, zero); cerr != nil {
				logx.WithContext(ctx).Errorf("%s cancel of the zero-stake order failed: %v", tag(e), cerr)
			}
		}
		return res, ferr
	}
	return p.record(ctx, k, e, res, after), nil
}

// notSettled is the wallet refusing a rollback because the order has no payout to take back.
func notSettled(err error) bool {
	return errors.Is(err, wallet.ErrInvalidOrderStatus) // a BizError with that code matches too
}

// move is the wallet call.
func (p *Processor) move(ctx context.Context, k kind, e Event) (*walletflow.Balance, error) {
	f, amount := p.f, money.ToYuan(e.Amount)
	switch k {
	case opBet:
		return f.Bet(ctx, walletflow.BetIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			RoundNo: e.RoundNo, Currency: e.Currency, Amount: amount, At: e.At})
	case opSettle:
		in := walletflow.SettleIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			Currency: e.Currency, Payout: amount}
		if e.SettleValid != nil {
			in.Valid, in.UpdateValid = money.ToYuan(*e.SettleValid), true
		}
		return f.Settle(ctx, in)
	case opCancel:
		return f.Cancel(ctx, walletflow.CancelIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			Currency: e.Currency, Refund: amount})
	case opRollback:
		return f.Rollback(ctx, walletflow.RollbackIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			Currency: e.Currency, Category: e.Category, Amount: amount})
	case opResettle:
		return f.Resettle(ctx, walletflow.ResettleIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			Currency: e.Currency, Payout: amount})
	case opAppend:
		return f.Append(ctx, walletflow.AppendIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			RoundNo: e.RoundNo, Currency: e.Currency, Category: e.Category, Extra: amount, At: e.At})
	case opJoin:
		return f.Append(ctx, walletflow.AppendIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			RoundNo: e.RoundNo, Currency: e.Currency, Category: e.Category, Extra: amount, At: e.At})
	case opDirect:
		return f.Direct(ctx, walletflow.DirectIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey, OrderKey: e.OrderKey,
			RoundNo: e.RoundNo, Currency: e.Currency, Amount: amount})
	}
	return nil, fmt.Errorf("callback: unknown operation %q", k.trans)
}

// failed records a wallet error (when the vendor keeps such rows) and returns it. The row has no TransType,
// so the duplicate check ignores it and the vendor's retry runs again.
func (p *Processor) failed(ctx context.Context, k kind, e Event, err error) error {
	if e.Tolerate {
		logx.WithContext(ctx).Infof("%s %s failed (tolerated): %v", tag(e), k.call, err)
		return err
	}
	logFailure(ctx, k, tag(e), err)
	if e.FailRow && (e.FailRowUnless == nil || !e.FailRowUnless(err)) {
		id := e.FailKey
		if id == "" {
			id = e.Key
		}
		p.f.Orders().Failed(ctx, &orders.Info{IntTransId: p.newID(), UserID: e.Account, RoundID: e.RoundID, TransId: id,
			CreateTime: time.Now()}, e.Request, k.call+" failed: "+err.Error())
	}
	if walletflow.IsInsufficientBalance(err) {
		return fmt.Errorf("%w: %w", ErrInsufficient, err)
	}
	return err
}

// record is everything after a successful wallet call. Nothing here can fail the operation.
func (p *Processor) record(ctx context.Context, k kind, e Event, res Result, after *walletflow.Balance) Result {
	res.After, res.WalletOrderID = *after, after.OrderID
	before := res.Before.Minor
	if res.Before == (walletflow.Balance{}) {
		before = after.Minor
	}
	now := time.Now()
	row := &orders.Info{
		TransId: e.Key, OrderID: e.OrderKey, UserID: e.Account, RoundID: e.RoundID, GameKey: e.GameKey, Currency: e.Currency,
		Amount: e.Amount, TransType: k.trans, Status: k.status, Balance: before, BalanceNew: after.Minor,
		IntTransId: p.newID(), WalletLogId: strconv.FormatInt(after.OrderID, 10), CreateTime: now, UpdateTime: now,
	}
	if res.Bet != nil {
		row.LastIntTransId = res.Bet.IntTransId
	}
	res.Row = row
	if e.Audit != nil {
		safely(ctx, e, "audit hook", func() { e.Audit(row, res) })
	}
	if e.Response != nil {
		safely(ctx, e, "response hook", func() { res.Body = e.Response(res) })
	}
	if !e.NoRow {
		p.f.Orders().Save(ctx, row, e.Request, res.Body, "")
	}
	if e.Valid != nil && !e.skip {
		if err := p.confirm(ctx, e); err != nil {
			// enrichment only (v1 rule): WARN, no alert; the valid bet can be confirmed later
			res.ConfirmErr = err
			logx.WithContext(ctx).Slowf("%s confirm valid failed: %v", tag(e), err)
		}
	}
	if e.AfterMoney != nil {
		safely(ctx, e, "after-money hook", func() { e.AfterMoney(ctx, e, res) })
	}
	return res
}

// confirm is the ConfirmValid an event asks for (nothing when it asks for none).
func (p *Processor) confirm(ctx context.Context, e Event) error {
	if e.Valid == nil {
		return nil
	}
	return p.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: e.Vendor, Username: e.Account, GameKey: e.GameKey,
		OrderKey: e.OrderKey, Valid: money.ToYuan(*e.Valid), BetCap: money.ToYuan(e.ValidCap)})
}

// safely keeps a panic in post-money code from turning a completed operation into a failed request.
func safely(ctx context.Context, e Event, what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			logx.WithContext(ctx).Errorf("%s %s panicked: %v\n%s", tag(e), what, r, debug.Stack())
			logx.Alert(tag(e) + " " + what + " panicked after the money moved")
		}
	}()
	fn()
}

func tag(e Event) string { return "[cb|" + e.Vendor + "|u=" + e.Account + "|k=" + e.Key + "]" }

// Reason is the wallet's own message for a failed call: the flow wraps a refusal for insufficient funds, and a vendor
// that keeps its own failure row wants the text as it was.
func Reason(err error) string {
	if u, ok := err.(interface{ Unwrap() []error }); ok && errors.Is(err, ErrInsufficient) {
		if es := u.Unwrap(); len(es) == 2 {
			return es[1].Error()
		}
	}
	return err.Error()
}

// settleError is a settle failure after the bet went through (Then only). It reads as the wallet's own error and
// matches ErrSettle.
type settleError struct{ error }

func (e settleError) Unwrap() error        { return e.error }
func (e settleError) Is(target error) bool { return target == ErrSettle }

// logFailure logs a failed wallet call at the level v1's logging policy gives it: insufficient balance is an expected
// outcome (INFO); any other wallet business error is WARN (INFO for a bet or credit, whose player just sees a refused
// bet); a transport failure is ours (ERROR).
func logFailure(ctx context.Context, k kind, tag string, err error) {
	l := logx.WithContext(ctx)
	var be *wallet.BizError
	switch {
	case walletflow.IsInsufficientBalance(err):
		l.Infof("%s %s failed: %v", tag, k.call, err)
	case errors.As(err, &be) && (k.trans == opBet.trans || k.trans == opDirect.trans):
		l.Infof("%s %s failed: %v", tag, k.call, err)
	case errors.As(err, &be):
		l.Slowf("%s %s failed: %v", tag, k.call, err) // go-zero's WARN
	default:
		l.Errorf("%s %s failed: %v", tag, k.call, err)
	}
}
