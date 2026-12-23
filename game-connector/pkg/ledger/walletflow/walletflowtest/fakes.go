// Package walletflowtest has in-memory fakes of walletflow's sockets, shared by the tests of
// every vendor callback. They record what they were asked and can be told to fail.
package walletflowtest

import (
	"context"
	"errors"
	"sync"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
)

// Wallet fakes game-vendor-service.
type Wallet struct {
	BalanceResult                    wallet.BalanceResult // returned by Balance
	CreateBalance, SettleBalance     int64                // minor-unit balances returned by Create / Settle
	CreateErr, SettleErr, ConfirmErr error
	CancelErr                        error
	CancelBalance                    int64
	ResettleErr                      error
	RollbackErr                      error
	RollbackBalance                  int64
	ResettleBalance                  int64
	OnCreate                         func() // called inside Create, e.g. to assert the player lock is held
	AppendErr                        error
	AppendBalance                    int64
	SettleOKFirst                    int // SettleErr applies only to settle calls after this many

	Creates   []wallet.CreateReq
	Settles   []wallet.SettleReq
	Confirms  []wallet.ConfirmValidReq
	Cancels   []wallet.CancelReq
	Resettles []wallet.ResettleReq
	Rollbacks []wallet.RollbackReq
	Appends   []wallet.AppendReq
}

func (f *Wallet) Balance(context.Context, string, int64, string) (*wallet.BalanceResult, error) {
	r := f.BalanceResult
	return &r, nil
}

func (f *Wallet) Create(_ context.Context, q wallet.CreateReq) (*wallet.CreateResult, error) {
	if f.OnCreate != nil {
		f.OnCreate()
	}
	f.Creates = append(f.Creates, q)
	if f.CreateErr != nil {
		return nil, f.CreateErr
	}
	return &wallet.CreateResult{OrderID: 99, Balance: f.CreateBalance}, nil
}

func (f *Wallet) Settle(_ context.Context, q wallet.SettleReq) (*wallet.SettleResult, error) {
	f.Settles = append(f.Settles, q)
	if f.SettleErr != nil && len(f.Settles) > f.SettleOKFirst {
		return nil, f.SettleErr
	}
	return &wallet.SettleResult{OrderID: 99, Balance: f.SettleBalance}, nil
}

func (f *Wallet) ConfirmValid(_ context.Context, q wallet.ConfirmValidReq) error {
	f.Confirms = append(f.Confirms, q)
	return f.ConfirmErr
}

func (f *Wallet) Cancel(_ context.Context, q wallet.CancelReq) (*wallet.CancelResult, error) {
	f.Cancels = append(f.Cancels, q)
	if f.CancelErr != nil {
		return nil, f.CancelErr
	}
	return &wallet.CancelResult{OrderID: 99, Balance: f.CancelBalance}, nil
}

func (f *Wallet) Resettle(_ context.Context, q wallet.ResettleReq) (*wallet.ResettleResult, error) {
	f.Resettles = append(f.Resettles, q)
	if f.ResettleErr != nil {
		return nil, f.ResettleErr
	}
	return &wallet.ResettleResult{OrderID: 99, Balance: f.ResettleBalance}, nil
}

func (f *Wallet) Rollback(_ context.Context, q wallet.RollbackReq) (*wallet.RollbackResult, error) {
	f.Rollbacks = append(f.Rollbacks, q)
	if f.RollbackErr != nil {
		return nil, f.RollbackErr
	}
	return &wallet.RollbackResult{OrderID: 99, Balance: f.RollbackBalance}, nil
}

// Orders is an in-memory order store: Save makes ByTransID find the order afterwards.
type Orders struct {
	mu          sync.Mutex
	Saved       []*orders.Info
	Reqs        []any          // raw vendor request of each Save
	Audited     []*orders.Info // audit-only failure rows
	FailReasons []string
	FailReqs    []any // the request each failure row was kept with
	IntIDs      map[string]int64
}

func NewOrders() *Orders { return &Orders{IntIDs: map[string]int64{}} }

func (f *Orders) ByTransID(_ context.Context, user, trans string) (*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.Saved {
		if o.UserID == user && o.TransId == trans {
			return o, nil
		}
	}
	return nil, nil
}

func (f *Orders) Save(_ context.Context, o *orders.Info, req, _ any, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Saved = append(f.Saved, o)
	f.Reqs = append(f.Reqs, req)
}

func (f *Orders) Failed(_ context.Context, o *orders.Info, req any, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Audited = append(f.Audited, o)
	f.FailReasons = append(f.FailReasons, reason)
	f.FailReqs = append(f.FailReqs, req)
}

func (f *Orders) LastByOrderID(_ context.Context, user, orderID string) (*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.Saved) - 1; i >= 0; i-- {
		if o := f.Saved[i]; o.UserID == user && o.OrderID == orderID {
			return o, nil
		}
	}
	return nil, nil
}

func (f *Orders) LastByRoundID(_ context.Context, user, roundID string) (*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.Saved) - 1; i >= 0; i-- {
		if o := f.Saved[i]; o.UserID == user && o.RoundID == roundID {
			return o, nil
		}
	}
	return nil, nil
}

func (f *Orders) Add(_ context.Context, o *orders.Info) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Saved = append(f.Saved, o)
	f.Reqs = append(f.Reqs, nil)
	return nil
}

func (f *Orders) SetIntID(_ context.Context, u, k string, id int64) error {
	f.IntIDs[u+"/"+k] = id
	return nil
}

func (f *Orders) IntID(_ context.Context, u, k string) int64 { return f.IntIDs[u+"/"+k] }

// Catalog resolves every game to Vendor (default "XPG").
type Catalog struct {
	Vendor string
	Err    error
}

func (f *Catalog) VendorOfGame(context.Context, string, string) (string, error) {
	if f.Err != nil {
		return "", f.Err
	}
	if f.Vendor == "" {
		return "XPG", nil
	}
	return f.Vendor, nil
}

// Locker counts how many locks are held right now and in total.
type Locker struct {
	Err    error
	Active int
	Total  int
	Users  []int64
}

func (f *Locker) LockUser(_ context.Context, id int64) (func(), error) {
	if f.Err != nil {
		return nil, errors.Join(errors.New("lock failed"), f.Err)
	}
	f.Active++
	f.Total++
	f.Users = append(f.Users, id)
	return func() { f.Active-- }, nil
}

// Currencies returns a fixed player currency and vendor currency list.
type Currencies struct {
	User   string
	Vendor []string
}

func (f Currencies) UserCurrency(context.Context, int64) string        { return f.User }
func (f Currencies) VendorCurrencies(context.Context, string) []string { return f.Vendor }

func (f *Wallet) AppendBet(_ context.Context, q wallet.AppendReq) (*wallet.AppendResult, error) {
	f.Appends = append(f.Appends, q)
	if f.AppendErr != nil {
		return nil, f.AppendErr
	}
	return &wallet.AppendResult{OrderID: 99, Balance: f.AppendBalance}, nil
}

func (f *Orders) all(user string) []*orders.Info {
	var out []*orders.Info
	for _, o := range f.Saved {
		if o.UserID == user {
			out = append(out, o)
		}
	}
	return out
}

func (f *Orders) FirstByRoundID(_ context.Context, user, round string) (*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.all(user) {
		if o.RoundID == round {
			return o, nil
		}
	}
	return nil, nil
}

func (f *Orders) OpenBets(_ context.Context, user, round string) ([]*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return orders.OpenBets(f.all(user), round), nil
}

// List returns the player's saved orders, newest first.
func (f *Orders) List(_ context.Context, user string) ([]*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*orders.Info
	for i := len(f.Saved) - 1; i >= 0; i-- {
		if f.Saved[i].UserID == user {
			out = append(out, f.Saved[i])
		}
	}
	return out, nil
}

func (f *Orders) Marker(ctx context.Context, user, trans string) (*orders.Info, error) {
	return f.ByTransID(ctx, user, trans)
}

func (f *Orders) Remove(_ context.Context, user, trans string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.Saved[:0:0]
	reqs := f.Reqs[:0:0]
	for i, o := range f.Saved {
		if o.UserID == user && o.TransId == trans {
			continue
		}
		kept = append(kept, o)
		reqs = append(reqs, f.Reqs[i])
	}
	f.Saved, f.Reqs = kept, reqs
	return nil
}

func (f *Orders) Update(_ context.Context, o *orders.Info) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.Saved {
		if c.UserID == o.UserID && c.TransId == o.TransId {
			f.Saved[i] = o
		}
	}
	return nil
}

func (f *Orders) RoundBets(_ context.Context, user, round string) ([]*orders.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*orders.Info
	for _, o := range f.all(user) {
		if o.RoundID == round && o.TransType == "bet" {
			out = append(out, o)
		}
	}
	return out, nil
}
