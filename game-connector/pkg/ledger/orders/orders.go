// Package orders remembers the wallet operations the gateway has performed for a player.
//
// Two copies are kept, exactly as the legacy gateway did:
//   - Redis, a per-player list of JSON orders: the fast path for duplicate detection.
//   - t_game_order_track, a durable audit row: the fallback once the Redis entry has expired,
//     so a vendor retrying an old transaction is still recognised.
//
// The Redis key and JSON are the legacy ones (wallet:wallet:orders_v2:<userID>, list of Info),
// so the old and new gateway can run side by side and see each other's orders.
package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/ent/vendordb/gameordertrack"
	"oa.98ent.com/p9/game-connector/ent/vendordb/predicate"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// Order status values.
const (
	StatusOpen      = 1
	StatusCancelled = 2
	StatusSettled   = 3
)

// Info is one order as cached in Redis. The JSON tags are the legacy wire format.
type Info struct {
	TransId        string    `json:"trans_id"`
	OrderID        string    `json:"order_id"`
	UserID         string    `json:"user_id"`
	Currency       string    `json:"currency"`
	Amount         int64     `json:"amount"`
	TransType      string    `json:"trans_type"` // bet, payout, cancel ...
	GameCatId      string    `json:"game_cat_id"`
	GameID         string    `json:"game_id"`
	GameKey        string    `json:"game_key"`
	ShoeID         string    `json:"shoe_id"`
	RoundID        string    `json:"round_id"`
	Balance        int64     `json:"balance"`
	BalanceNew     int64     `json:"balance_new"`
	IntTransId     string    `json:"int_trans_id"`
	LastIntTransId string    `json:"last_trans_id"`
	WalletLogId    string    `json:"wallet_log_id"`
	Status         int       `json:"status"`
	CreateTime     time.Time `json:"create_time"`
	UpdateTime     time.Time `json:"update_time"`
	Selection      string    `json:"selection,omitempty"`
}

// Options are the cache settings (etcd "cache" key). Zero values use the legacy defaults.
type Options struct {
	OrderTTL  time.Duration // default 24h
	MaxOrders int64         // per player, default 1000
}

type Store struct {
	rds   *redis.Redis
	track *db.Vendor
	opt   Options

	ch   chan *vendordb.GameOrderTrack
	done chan struct{}
	once sync.Once
}

func New(rds *redis.Redis, track *db.Vendor, opt Options) *Store {
	if opt.OrderTTL <= 0 {
		opt.OrderTTL = 24 * time.Hour
	}
	if opt.MaxOrders <= 0 {
		opt.MaxOrders = 1000
	}
	s := &Store{rds: rds, track: track, opt: opt, ch: make(chan *vendordb.GameOrderTrack, 1024), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		for t := range s.ch {
			s.insert(t)
		}
	}()
	return s
}

func ordersKey(userID string) string { return "wallet:wallet:orders_v2:" + userID }
func intIDKey(userID, orderKey string) string {
	return fmt.Sprintf("wallet:wallet:int_order:%s:%s", userID, orderKey)
}

// Add pushes an order onto the player's Redis list (newest first, capped, with a TTL).
func (s *Store) Add(ctx context.Context, o *Info) error {
	data, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("marshal order: %w", err)
	}
	key := ordersKey(o.UserID)
	return s.rds.PipelinedCtx(ctx, func(p redis.Pipeliner) error {
		p.LPush(ctx, key, data)
		p.LTrim(ctx, key, 0, s.opt.MaxOrders-1)
		p.Expire(ctx, key, s.opt.OrderTTL)
		return nil
	})
}

// ByTransID finds a player's order by the vendor's transaction id: Redis first, then the
// audit table (and a hit there is copied back into Redis). Returns (nil, nil) when unknown.
func (s *Store) ByTransID(ctx context.Context, userID, transID string) (*Info, error) {
	if userID == "" || transID == "" {
		return nil, errors.New("userID and transID are required")
	}
	if vals, err := s.rds.LrangeCtx(ctx, ordersKey(userID), 0, -1); err == nil {
		for _, v := range vals {
			var o Info
			if json.Unmarshal([]byte(v), &o) == nil && o.TransId == transID {
				return &o, nil
			}
		}
	}
	row, err := s.latest(ctx, userID, gameordertrack.ExtTransactionID(transID))
	if vendordb.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		logx.WithContext(ctx).Errorf("[orders] db fallback failed u=%s trans=%s: %v", userID, transID, err)
		return nil, nil // legacy: a failing fallback means "not found", the vendor call still proceeds
	}
	o := fromTrack(row)
	if err := s.Add(ctx, o); err != nil {
		logx.WithContext(ctx).Errorf("[orders] redis back-fill failed u=%s trans=%s: %v", userID, transID, err)
	}
	return o, nil
}

// UpdateStatus rewrites a cached order's status and resulting balance (a sweeper settled it later).
// Only the Redis copy changes; a missing order is not an error.
func (s *Store) UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error {
	key := ordersKey(userID)
	vals, err := s.rds.LrangeCtx(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	for i, v := range vals {
		var o Info
		if json.Unmarshal([]byte(v), &o) != nil || o.TransId != transID {
			continue
		}
		o.Status, o.BalanceNew, o.UpdateTime = status, balanceNew, time.Now()
		data, err := json.Marshal(&o)
		if err != nil {
			return err
		}
		return s.rds.PipelinedCtx(ctx, func(p redis.Pipeliner) error { p.LSet(ctx, key, int64(i), data); return nil })
	}
	return nil
}

// LastByOrderID finds the player newest record for the vendor order id (the bet id): Redis first,
// then the audit table. Returns (nil, nil) when unknown.
// ponytail: the DB fallbacks filter on user_id and order_id / round_id; check their EXPLAIN on the real table before relying on them for heavy players.
func (s *Store) LastByOrderID(ctx context.Context, userID, orderID string) (*Info, error) {
	return s.lastBy(ctx, userID, orderID, "order", func(o *Info) string { return o.OrderID }, gameordertrack.OrderID)
}

// LastByRoundID is LastByOrderID for the round id.
func (s *Store) LastByRoundID(ctx context.Context, userID, roundID string) (*Info, error) {
	return s.lastBy(ctx, userID, roundID, "round", func(o *Info) string { return o.RoundID }, gameordertrack.RoundID)
}

func (s *Store) lastBy(ctx context.Context, userID, id, what string, field func(*Info) string,
	match func(string) predicate.GameOrderTrack) (*Info, error) {
	if userID == "" || id == "" {
		return nil, errors.New("userID and " + what + " id are required")
	}
	var latest *Info
	if vals, err := s.rds.LrangeCtx(ctx, ordersKey(userID), 0, -1); err == nil {
		for _, v := range vals {
			var o Info
			if json.Unmarshal([]byte(v), &o) == nil && field(&o) == id && (latest == nil || o.CreateTime.After(latest.CreateTime)) {
				c := o
				latest = &c
			}
		}
	}
	if latest != nil {
		return latest, nil
	}
	row, err := s.latest(ctx, userID, match(id))
	if vendordb.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		logx.WithContext(ctx).Errorf("[orders] db fallback failed u=%s %s=%s: %v", userID, what, id, err)
		return nil, nil
	}
	return fromTrack(row), nil
}

// Save records a completed wallet operation: Redis now, the audit row asynchronously.
// req and rsp are the raw vendor request and response, kept in the audit row. Failures are
// logged, never returned (legacy: bookkeeping must not fail the vendor callback).
func (s *Store) Save(ctx context.Context, o *Info, req, rsp any, errReason string) {
	if o == nil {
		return
	}
	if err := s.Add(ctx, o); err != nil {
		logx.WithContext(ctx).Errorf("[orders] redis write failed u=%s trans=%s: %v", o.UserID, o.TransId, err)
		logx.Alert("[orders] redis write failed u=" + o.UserID + " trans=" + o.TransId) // the duplicate check reads this
	}
	t := toTrack(o, req, rsp, errReason)
	select {
	case s.ch <- t:
	default:
		s.insert(t) // queue full: write inline so the row is never dropped
	}
}

// Failed records a failed wallet call in the audit table only. It deliberately does not touch the Redis
// order list: that list is what the duplicate check reads, and a failed call must stay retryable.
func (s *Store) Failed(ctx context.Context, o *Info, req any, reason string) {
	if o == nil {
		return
	}
	t := toTrack(o, req, nil, reason)
	t.ResponseData = nil
	select {
	case s.ch <- t:
	default:
		s.insert(t)
	}
}

// latest is the player's newest real order row (not an audit-only row) matching p.
func (s *Store) latest(ctx context.Context, userID string, p predicate.GameOrderTrack) (*vendordb.GameOrderTrack, error) {
	return s.track.GameOrderTrack.Query().
		Where(gameordertrack.UserID(userID), p, gameordertrack.TransTypeNEQ("")).
		Order(vendordb.Desc(gameordertrack.FieldCreateAt, gameordertrack.FieldID)).
		First(ctx)
}

func (s *Store) insert(t *vendordb.GameOrderTrack) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := s.track.GameOrderTrack.Create().
		SetIntTransactionID(t.IntTransactionID).SetExtTransactionID(t.ExtTransactionID).SetWalletLogID(t.WalletLogID).
		SetRoundID(t.RoundID).SetNillableRequestData(t.RequestData).SetNillableResponseData(t.ResponseData).
		SetErrorReason(t.ErrorReason).SetUserID(t.UserID).SetOrderID(t.OrderID).SetCurrency(t.Currency).SetAmount(t.Amount).
		SetTransType(t.TransType).SetGameCatID(t.GameCatID).SetGameID(t.GameID).SetGameKey(t.GameKey).SetShoeID(t.ShoeID).
		SetBalance(t.Balance).SetBalanceNew(t.BalanceNew).SetLastIntTransID(t.LastIntTransID).SetStatus(t.Status).
		SetCreateAt(t.CreateAt).SetUpdateAt(t.UpdateAt).
		Exec(ctx)
	if err != nil {
		logx.Errorf("[orders] audit insert failed u=%s trans=%s: %v", t.UserID, t.ExtTransactionID, err)
		logx.Alert("[orders] audit insert failed u=" + t.UserID + " trans=" + t.ExtTransactionID)
	}
}

// Close flushes queued audit rows. Call it once at shutdown, after nothing can Save any more.
func (s *Store) Close() {
	s.once.Do(func() { close(s.ch) })
	<-s.done
}

// SetIntID remembers game-vendor-service's own order id for a vendor order key, so a later
// settle can name the order exactly.
func (s *Store) SetIntID(ctx context.Context, userID, orderKey string, id int64) error {
	return s.rds.SetexCtx(ctx, intIDKey(userID, orderKey), strconv.FormatInt(id, 10), int(s.opt.OrderTTL.Seconds()))
}

// IntID returns the id stored by SetIntID, or the order's wallet log id (same value) from the
// order list / audit table, or 0 when neither knows it.
func (s *Store) IntID(ctx context.Context, userID, orderKey string) int64 {
	if v, err := s.rds.GetCtx(ctx, intIDKey(userID, orderKey)); err == nil && v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			return id
		}
	}
	o, _ := s.ByTransID(ctx, userID, orderKey)
	if o == nil {
		return 0
	}
	id, _ := strconv.ParseInt(o.WalletLogId, 10, 64)
	return id
}

func toTrack(o *Info, req, rsp any, errReason string) *vendordb.GameOrderTrack {
	reqJSON, _ := json.Marshal(req)
	rspJSON, _ := json.Marshal(rsp)
	reqText, rspText := string(reqJSON), string(rspJSON)
	now := time.Now().UnixMilli()
	return &vendordb.GameOrderTrack{
		IntTransactionID: o.IntTransId, ExtTransactionID: o.TransId, WalletLogID: o.WalletLogId, RoundID: o.RoundID,
		RequestData: &reqText, ResponseData: &rspText,
		ErrorReason: errReason, CreateAt: now, UpdateAt: now,
		UserID: o.UserID, OrderID: o.OrderID, Currency: o.Currency, Amount: o.Amount, TransType: o.TransType,
		GameCatID: o.GameCatId, GameID: o.GameID, GameKey: o.GameKey, ShoeID: o.ShoeID,
		Balance: o.Balance, BalanceNew: o.BalanceNew, LastIntTransID: o.LastIntTransId, Status: int64(o.Status),
	}
}

func fromTrack(t *vendordb.GameOrderTrack) *Info {
	o := &Info{
		TransId: t.ExtTransactionID, OrderID: t.OrderID, UserID: t.UserID, Currency: t.Currency, Amount: t.Amount,
		TransType: t.TransType, GameCatId: t.GameCatID, GameID: t.GameID, GameKey: t.GameKey, ShoeID: t.ShoeID,
		RoundID: t.RoundID, Balance: t.Balance, BalanceNew: t.BalanceNew, IntTransId: t.IntTransactionID,
		LastIntTransId: t.LastIntTransID, WalletLogId: t.WalletLogID, Status: int(t.Status),
	}
	if t.CreateAt > 0 {
		o.CreateTime = time.UnixMilli(t.CreateAt)
	}
	if t.UpdateAt > 0 {
		o.UpdateTime = time.UnixMilli(t.UpdateAt)
	}
	return o
}
