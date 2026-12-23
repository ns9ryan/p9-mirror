// Package saba is the SABA sportsbook vendor: game launch (create the member once, then GetSabaUrl), the ticket records its callbacks
// keep, and the vendor-user lookup. The callbacks are in internal/logic/saba.
package saba

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb/vendormember"
	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "SABA"

// Config is t_vendor_config.settings for SABA (same keys as the legacy gateway).
type Config struct {
	VendorID         string `json:"vendor_id"` // also the key every callback carries
	BaseAPIURL       string `json:"base_api_url"`
	LaunchURLPath    string `json:"launch_url_path"`
	CreateMemberPath string `json:"create_member_path"`
	OperatorID       string `json:"operator_id"`
	Currency         int    `json:"currency"` // the SABA currency id sent to CreateMember
}

func (c *Config) Validate() error { return nil }

const (
	// createMemberSettleWait is how long SABA asks us to wait between CreateMember and GetSabaUrl.
	createMemberSettleWait = 2 * time.Second
	defaultOddsType        = 3 // decimal
	betTTL                 = 180 * 24 * time.Hour
)

// ---- state ----------------------------------------------------------------------------------------

// State keeps the ticket records (refId to "<licenseeTxId>|<round>") and reads the vendor-user mapping, under the legacy keys.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func betKey(refID string) string { return "wallet:wallet:saba:bet:" + refID }

// SetBet stores the ticket record. Settlement can arrive long after the bet (outrights take months), so it lives for 180 days.
func (s *State) SetBet(ctx context.Context, refID, licenseeTxID string) error {
	return s.rds.SetexCtx(ctx, betKey(refID), licenseeTxID, int(betTTL/time.Second))
}

// ErrNoBet is a ticket with no record. The legacy lookup failed the same way on a missing key (a Redis nil is an error there), and the
// callbacks answer it as a system error.
var ErrNoBet = errors.New("saba: no record of the ticket")

func (s *State) Bet(ctx context.Context, refID string) (string, error) {
	v, err := s.rds.GetCtx(ctx, betKey(refID))
	if err != nil {
		return "", err
	}
	if v == "" {
		return "", ErrNoBet
	}
	return v, nil
}

// UserName turns the vendor user id back into the platform account name: the vendor-user mapping when there is one, else "user<id>".
func (s *State) UserName(ctx context.Context, playerID string) string {
	if v, _ := s.rds.GetCtx(ctx, "vendor_user:"+Code+":"+playerID); v != "" {
		return v
	}
	if id, err := strconv.ParseInt(playerID, 10, 64); err == nil {
		return "user" + strconv.FormatInt(id, 10)
	}
	return playerID
}

// ---- launch ---------------------------------------------------------------------------------------

// Members is the record of members created on SABA (t_vendor_member).
type Members interface {
	Exists(ctx context.Context, vendorCode string, userID int64) (bool, error)
	// InsertIgnore records a member; an existing row for (vendor_code, user_id) is left untouched, so
	// concurrent first logins are safe.
	InsertIgnore(ctx context.Context, vendorCode string, userID, currency int64) error
}

type members struct{ db *db.Vendor }

// NewMembers is Members on the game-vendor database.
func NewMembers(d *db.Vendor) Members { return members{d} }

func (m members) Exists(ctx context.Context, vendorCode string, userID int64) (bool, error) {
	return m.db.VendorMember.Query().Where(vendormember.VendorCode(vendorCode), vendormember.UserID(userID)).Exist(ctx)
}

func (m members) InsertIgnore(ctx context.Context, vendorCode string, userID, currency int64) error {
	err := m.db.VendorMember.Create().SetVendorCode(vendorCode).SetUserID(userID).SetCurrency(currency).
		OnConflictColumns(vendormember.FieldVendorCode, vendormember.FieldUserID).DoNothing().Exec(ctx)
	if errors.Is(err, stdsql.ErrNoRows) { // nothing inserted: the row was already there
		return nil
	}
	return err
}

type Launcher struct {
	cfg     *vendorcfg.Store
	members Members
	http    call.HTTPDoer
	wait    time.Duration
}

func NewLauncher(cfg *vendorcfg.Store, m Members, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, members: m, http: h, wait: createMemberSettleWait}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type apiRsp struct {
	ErrorCode int    `json:"error_code"`
	Message   string `json:"message"`
	Data      string `json:"Data"`
}

func (l *Launcher) postForm(ctx context.Context, base, path string, form url.Values) (apiRsp, error) {
	_, raw, err := call.Do(ctx, l.http, "POST", strings.TrimRight(base, "/")+"/"+strings.TrimLeft(path, "/"), []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return apiRsp{}, err
	}
	var r apiRsp
	if err := json.Unmarshal(raw, &r); err != nil {
		return apiRsp{}, fmt.Errorf("parse response: %w", err)
	}
	return r, nil
}

// Launch returns the SABA launch URL. A member already created is found in the database and goes straight to GetSabaUrl; an unknown
// player is created on SABA first (and recorded), then GetSabaUrl is called after the wait SABA requires.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.LaunchURLPath == "" || cfg.VendorID == "" {
		return nil, errors.New("saba: base_api_url / launch_url_path / vendor_id not configured")
	}
	userID, _ := strconv.ParseInt(p.UserId, 10, 64)
	username := "user" + strconv.FormatInt(userID, 10)

	known, err := l.members.Exists(ctx, p.VenCode, userID)
	if err != nil {
		return nil, fmt.Errorf("saba: member lookup failed: %w", err)
	}
	if !known {
		form := url.Values{}
		form.Set("vendor_id", cfg.VendorID)
		form.Set("vendor_member_id", username)
		form.Set("username", username)
		form.Set("oddstype", strconv.Itoa(defaultOddsType))
		form.Set("currency", strconv.Itoa(cfg.Currency))
		form.Set("maxtransfer", "9999999999")
		form.Set("mintransfer", "0")
		form.Set("operatorId", cfg.OperatorID)
		var created apiRsp
		if cfg.CreateMemberPath == "" {
			created = apiRsp{ErrorCode: -1, Message: "saba: base_api_url / create_member_path not configured"}
		} else if created, err = l.postForm(ctx, cfg.BaseAPIURL, cfg.CreateMemberPath, form); err != nil {
			created = apiRsp{ErrorCode: -1, Message: fmt.Sprintf("saba: create member request failed: %v", err)}
		}
		if created.ErrorCode != 0 && created.ErrorCode != 2 && created.ErrorCode != 6 {
			// create failed: nothing is recorded
			return nil, fmt.Errorf("saba: create member failed: error_code=%d message=%s", created.ErrorCode, created.Message)
		}
		// Reached on success (0) and on duplicate (2/6). A duplicate means SABA has the member but we have no row (an earlier insert
		// failed after a successful create): recording it repairs the table. An insert failure is not fatal.
		if err := l.members.InsertIgnore(ctx, p.VenCode, userID, int64(cfg.Currency)); err != nil {
			logx.WithContext(ctx).Errorf("[saba|login|u=%s] record member failed: %v", username, err)
		}
		select {
		case <-time.After(l.wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	form := url.Values{}
	form.Set("vendor_id", cfg.VendorID)
	form.Set("vendor_member_id", username)
	form.Set("platform", "2") // 1 PC, 2 mobile
	r, err := l.postForm(ctx, cfg.BaseAPIURL, cfg.LaunchURLPath, form)
	if err != nil {
		return nil, fmt.Errorf("saba: launch request failed: %w", err)
	}
	if r.ErrorCode != 0 {
		return nil, fmt.Errorf("saba: GetSabaUrl failed: error_code=%d message=%s", r.ErrorCode, r.Message)
	}
	if r.Data == "" {
		return nil, errors.New("saba: empty launch URL in response")
	}
	return Rsp{Username: username, GameUrl: r.Data}, nil
}
