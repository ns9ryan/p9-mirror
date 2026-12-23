package softswiss

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/ent/vendordb/softswissextra"
	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// QueueName gives the legacy Redis keys wallet:softswiss:settle:pending / :cursor.
const QueueName = "softswiss"

// pendingDataTTL bounds the stored bet of an unfinished round. The legacy key never expires; the sweeper settles or drops a round
// within a day, and this TTL covers a round it cannot reach.
const pendingDataTTL = 7 * 24 * time.Hour

// PendingBet is a bet whose round is not finished yet. JSON field names are the legacy ones, so a round
// opened by one gateway can be finished by the other.
type PendingBet struct {
	VenCode      string  `json:"venCode"`
	GameTypeID   string  `json:"gameTypeId"`
	TransferNo   string  `json:"transferNo"`
	RoundNo      string  `json:"roundNo"`
	LoginName    string  `json:"loginName"`
	Currency     string  `json:"currency"`
	BetAmount    float64 `json:"betAmount"`
	WinAmount    float64 `json:"winAmount"`
	PayoutAmount float64 `json:"payoutAmount"`
}

// State is what the callbacks keep in the gateway's Redis between calls.
type State struct {
	rds *redis.Redis
	q   *sweep.Queue
}

func NewState(rds *redis.Redis, q *sweep.Queue) *State { return &State{rds: rds, q: q} }

func pendingDataKey(playerID, roundID string) string {
	return fmt.Sprintf("softswiss:pending:data:%s:%s", playerID, roundID)
}

// EnqueueBet remembers the first bet of an unfinished round (a later bet of the round does not replace it).
// playerID is the vendor's player id, as the legacy gateway keyed it.
func (s *State) EnqueueBet(ctx context.Context, playerID, roundID string, b PendingBet) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if _, err := s.rds.SetnxExCtx(ctx, pendingDataKey(playerID, roundID), string(data), int(pendingDataTTL.Seconds())); err != nil {
		return err
	}
	return s.q.Enqueue(ctx, playerID, roundID)
}

// ErrNoPendingBet means the round has no stored bet (never queued, already finished, or expired).
var ErrNoPendingBet = errors.New("softswiss: pending bet not found")

func (s *State) PendingBet(ctx context.Context, playerID, roundID string) (*PendingBet, error) {
	raw, err := s.rds.GetCtx(ctx, pendingDataKey(playerID, roundID))
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, ErrNoPendingBet
	}
	var b PendingBet
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return nil, fmt.Errorf("softswiss: decode pending bet: %w", err)
	}
	return &b, nil
}

func (s *State) DequeueBet(ctx context.Context, playerID, roundID string) error {
	if err := s.q.Dequeue(ctx, playerID, roundID); err != nil {
		return err
	}
	_, err := s.rds.DelCtx(ctx, pendingDataKey(playerID, roundID))
	return err
}

// A rollback can arrive before the bet it undoes. The marker tells the bet, when it shows up, to stay
// cancelled. The key is the legacy one.
func rollbackKey(account, transID string) string {
	return fmt.Sprintf("pending_rollback:%s:%s", account, transID)
}

func (s *State) MarkRollback(ctx context.Context, account, transID string, ttl time.Duration) error {
	data, err := json.Marshal(map[string]any{"amount": 0, "created_at": time.Now()})
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, rollbackKey(account, transID), string(data), int(ttl.Seconds()))
}

func (s *State) RollbackMarked(ctx context.Context, account, transID string) bool {
	v, err := s.rds.GetCtx(ctx, rollbackKey(account, transID))
	return err == nil && v != ""
}

func (s *State) ClearRollback(ctx context.Context, account, transID string) error {
	_, err := s.rds.DelCtx(ctx, rollbackKey(account, transID))
	return err
}

// Issue is a free-spins / free-chips / bonus grant made through the Issue route (t_softswiss_extra).
type Issue struct {
	IssueID  string
	Type     string // freespins, freechips or bonus
	UserID   string
	Quantity int64
	Status   string // active, finished or cancelled
}

// ErrIssueNotFound is returned when no grant has the issue id.
var ErrIssueNotFound = errors.New("softswiss: issue not found")

// Issues stores the grants. Finish and Cancel calls carry only the issue id, so the player comes from here.
type Issues interface {
	Save(ctx context.Context, i Issue) error
	Get(ctx context.Context, issueID string) (*Issue, error)
	SetStatus(ctx context.Context, issueID, status string) error
}

// IssueStore is Issues on the game-vendor database.
type IssueStore struct{ db *db.Vendor }

func NewIssueStore(db *db.Vendor) *IssueStore { return &IssueStore{db: db} }

func (s *IssueStore) Save(ctx context.Context, i Issue) error {
	return s.db.SoftSwissExtra.Create().SetIssueID(i.IssueID).SetType(i.Type).SetUserID(i.UserID).
		SetQuantity(i.Quantity).SetStatus(i.Status).Exec(ctx)
}

func (s *IssueStore) Get(ctx context.Context, issueID string) (*Issue, error) {
	r, err := s.db.SoftSwissExtra.Query().Where(softswissextra.IssueID(issueID)).First(ctx)
	if vendordb.IsNotFound(err) {
		return nil, ErrIssueNotFound
	}
	if err != nil {
		return nil, err
	}
	return &Issue{IssueID: r.IssueID, Type: r.Type, UserID: r.UserID, Quantity: r.Quantity, Status: r.Status}, nil
}

func (s *IssueStore) SetStatus(ctx context.Context, issueID, status string) error {
	return s.db.SoftSwissExtra.Update().Where(softswissextra.IssueID(issueID)).SetStatus(status).Exec(ctx)
}
