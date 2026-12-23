package bogame

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	entgame "oa.98ent.com/p9/game-connector/ent/vendordb/game"

	"github.com/zeromicro/go-zero/core/logx"
)

// Param is one CSV row; the JSON tags are the legacy response keys.
type Param struct {
	VenName      string `json:"ven_name"`
	VenGameCat   string `json:"ven_game_cat"`
	VenGameID    int    `json:"ven_game_id"`
	VenGameName  string `json:"ven_game_name"`
	GameImageURL string `json:"game_image_url"`
	VenGameKey   string `json:"ven_game_key"`
	CatId        int    `json:"cat_id"`
	VenId        int    `json:"ven_id"`
	GroupId      int    `json:"group_id"`
	ChanId       int    `json:"chan_id"`
}

type FieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

type GameUpdate struct {
	Id         int64         `json:"id"`
	VenGameCat string        `json:"ven_game_cat"`
	Changes    []FieldChange `json:"changes"`
}

// Plan is what a CSV would change; it is also the response of preview and run.
type Plan struct {
	InsertCount int           `json:"insert_count"`
	UpdateCount int           `json:"update_count"`
	Inserts     []Param       `json:"inserts"`
	Updates     []*GameUpdate `json:"updates"`

	targets []*target // full merged rows, for the write
}

type game struct {
	Id         int64
	CatId      int64
	GroupId    int64
	VenId      int64
	ChanId     int64
	Name       string
	VenName    string
	VenKey     string
	VenGameCat string
	VenGameId  string
	Image      string
}

type target struct{ game }

const maxCSVBytes = 20 << 20

var sheetID = regexp.MustCompile(`/spreadsheets/d/([a-zA-Z0-9_-]+)`)

// resolveSource turns a Google Sheets link (as copied from the address bar) into its CSV export URL;
// any other URL is left alone.
func resolveSource(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "docs.google.com" {
		return raw
	}
	m := sheetID.FindStringSubmatch(u.Path)
	if m == nil {
		return raw
	}
	gid := u.Query().Get("gid")
	if gid == "" {
		if frag, err := url.ParseQuery(u.Fragment); err == nil {
			gid = frag.Get("gid")
		}
	}
	if gid == "" {
		gid = "0"
	}
	return fmt.Sprintf("https://docs.google.com/spreadsheets/d/%s/export?format=csv&gid=%s", m[1], gid)
}

var cgnat = mustCIDR("100.64.0.0/10")

func mustCIDR(s string) *net.IPNet { _, n, _ := net.ParseCIDR(s); return n }

// publicHostOnly refuses a host that resolves to a loopback, private, link-local (which includes
// cloud metadata addresses), unspecified or multicast address. The legacy code fetched any URL the
// caller named, which let the endpoint be used to reach internal services.
// ponytail: checked before the request, not at connect time, so DNS rebinding between the check and
// the dial is not covered; pin the dialed IP if that threat matters.
func publicHostOnly(ctx context.Context, host string) error {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("cannot resolve %s", host)
	}
	for _, a := range ips {
		ip := a.IP
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsUnspecified() || ip.IsMulticast() || cgnat.Contains(ip) {
			return fmt.Errorf("%s resolves to a non-public address", host)
		}
	}
	return nil
}

// fetch downloads the CSV, with the host check on the first request and on every redirect.
func (s *Service) fetch(ctx context.Context, raw string) (io.ReadCloser, error) {
	src := resolveSource(raw)
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("failed to get file")
	}
	if err := s.checkHost(ctx, u.Hostname()); err != nil {
		logx.WithContext(ctx).Errorf("bulk update source refused: %v", err)
		return nil, fmt.Errorf("failed to get file")
	}
	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return s.checkHost(req.Context(), req.URL.Hostname())
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get file")
	}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != 200 {
		if resp != nil {
			resp.Body.Close()
		}
		logx.WithContext(ctx).Errorf("failed to get file")
		return nil, fmt.Errorf("failed to get file")
	}
	return resp.Body, nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n } // a bad number reads as 0, as before

func parseCSV(r io.Reader) ([]Param, error) {
	cr := csv.NewReader(io.LimitReader(r, maxCSVBytes+1))
	headers, err := cr.Read()
	if err != nil {
		return nil, err
	}
	var out []Param
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		empty := true
		for _, v := range row {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		var p Param
		for i, h := range headers {
			v := row[i]
			switch h {
			case "ven_name":
				p.VenName = v
			case "ven_game_cat":
				p.VenGameCat = v
			case "ven_game_id":
				p.VenGameID = atoi(v)
			case "ven_game_name":
				p.VenGameName = v
			case "game_image_url":
				p.GameImageURL = v
			case "ven_game_key":
				p.VenGameKey = v
			case "cat_id":
				p.CatId = atoi(v)
			case "ven_id":
				p.VenId = atoi(v)
			case "group_id":
				p.GroupId = atoi(v)
			case "chan_id":
				p.ChanId = atoi(v)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// changedColumns names the managed columns whose value differs between the live row and the target.
func changedColumns(cur, tgt game) []string {
	var c []string
	add := func(diff bool, name string) {
		if diff {
			c = append(c, name)
		}
	}
	add(tgt.Name != cur.Name, "name")
	add(tgt.VenKey != cur.VenKey, "ven_key")
	add(tgt.VenName != cur.VenName, "ven_name")
	add(tgt.Image != cur.Image, "image")
	add(tgt.VenGameId != cur.VenGameId, "ven_game_id")
	add(tgt.CatId != cur.CatId, "cat_id")
	add(tgt.VenId != cur.VenId, "ven_id")
	add(tgt.GroupId != cur.GroupId, "group_id")
	add(tgt.ChanId != cur.ChanId, "chan_id")
	return c
}

func fieldChanges(cur, tgt game, cols []string) []FieldChange {
	out := make([]FieldChange, 0, len(cols))
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	for _, col := range cols {
		var from, to string
		switch col {
		case "name":
			from, to = cur.Name, tgt.Name
		case "ven_key":
			from, to = cur.VenKey, tgt.VenKey
		case "ven_name":
			from, to = cur.VenName, tgt.VenName
		case "image":
			from, to = cur.Image, tgt.Image
		case "ven_game_id":
			from, to = cur.VenGameId, tgt.VenGameId
		case "cat_id":
			from, to = n(cur.CatId), n(tgt.CatId)
		case "ven_id":
			from, to = n(cur.VenId), n(tgt.VenId)
		case "group_id":
			from, to = n(cur.GroupId), n(tgt.GroupId)
		case "chan_id":
			from, to = n(cur.ChanId), n(tgt.ChanId)
		}
		out = append(out, FieldChange{Field: col, From: from, To: to})
	}
	return out
}

func fromRow(r *vendordb.Game) game {
	return game{Id: r.ID, CatId: r.CatID, GroupId: r.GroupID, VenId: r.VenID, ChanId: r.ChanID,
		Name: r.Name, VenName: r.VenName, VenKey: r.VenKey, VenGameCat: r.VenGameCat,
		VenGameId: r.VenGameID, Image: r.Image}
}

// buildPlan fetches the CSV and diffs it against the games table, matching rows on ven_game_cat.
// It writes nothing, so preview and run show and apply exactly the same plan.
func (s *Service) buildPlan(ctx context.Context, rawURL string) (*Plan, int64, error) {
	body, err := s.fetch(ctx, rawURL)
	if err != nil {
		return nil, 0, err
	}
	defer body.Close()
	rows, err := parseCSV(body)
	if err != nil {
		return nil, 0, err
	}

	// a failed read must stop here: with an empty map every CSV row would be planned as a new game
	live, err := s.db.Game.Query().All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("GetAllGameTables|%v", err)
	}
	byCat := make(map[string]game, len(live))
	for _, r := range live {
		g := fromRow(r)
		byCat[g.VenGameCat] = g
	}

	plan := &Plan{}
	for _, c := range rows {
		cur, ok := byCat[c.VenGameCat]
		if !ok {
			plan.Inserts = append(plan.Inserts, c)
			continue
		}
		tgt := cur
		tgt.Name, tgt.VenKey, tgt.VenName, tgt.Image = c.VenName, c.VenGameKey, c.VenGameName, c.GameImageURL
		tgt.VenGameId = strconv.Itoa(c.VenGameID)
		tgt.CatId, tgt.VenId, tgt.GroupId, tgt.ChanId = int64(c.CatId), int64(c.VenId), int64(c.GroupId), int64(c.ChanId)
		if cols := changedColumns(cur, tgt); len(cols) > 0 {
			plan.Updates = append(plan.Updates, &GameUpdate{Id: cur.Id, VenGameCat: cur.VenGameCat, Changes: fieldChanges(cur, tgt, cols)})
			plan.targets = append(plan.targets, &target{tgt})
		}
	}
	plan.InsertCount, plan.UpdateCount = len(plan.Inserts), len(plan.Updates)
	return plan, int64(plan.InsertCount + plan.UpdateCount), nil
}

// Preview returns what the CSV would change, without changing anything.
func (s *Service) Preview(ctx context.Context, rawURL string) (*Plan, int64, error) {
	return s.buildPlan(ctx, rawURL)
}

// Run builds the same plan and applies it. A partial failure returns an error, as before.
func (s *Service) Run(ctx context.Context, rawURL string) (*Plan, int64, error) {
	plan, total, err := s.buildPlan(ctx, rawURL)
	if err != nil {
		return nil, 0, err
	}
	if err := s.apply(ctx, plan); err != nil {
		return plan, total, err
	}
	return plan, total, nil
}

func (s *Service) apply(ctx context.Context, plan *Plan) error {
	lg := logx.WithContext(ctx)
	var failures []string

	for _, in := range plan.Inserts {
		if err := s.eng.Insert(ctx, map[string]any{
			"name": in.VenName, "ven_game_cat": in.VenGameCat, "ven_key": in.VenGameKey, "ven_name": in.VenGameName,
			"image": in.GameImageURL, "code": in.VenName, "ven_game_id": "0", "status": 1, "createAt": s.now().UnixMilli(),
			"cat_id": in.CatId, "ven_id": in.VenId, "group_id": in.GroupId, "chan_id": in.ChanId,
		}); err != nil {
			lg.Errorf("Insert error|ven_game_name=%s err=%v", in.VenGameName, err)
			failures = append(failures, fmt.Sprintf("insert:%s(%v)", in.VenGameName, err))
		}
	}

	for _, t := range plan.targets {
		// compare with the live row again: the plan was built moments ago and may be stale by now
		live, err := s.db.Game.Query().Where(entgame.ID(t.Id)).All(ctx)
		if err != nil {
			failures = append(failures, fmt.Sprintf("update:%d(lookup: %v)", t.Id, err))
			continue
		}
		if len(live) == 0 {
			failures = append(failures, fmt.Sprintf("update:%d(not found)", t.Id))
			continue
		}
		cols := changedColumns(fromRow(live[0]), t.game)
		if len(cols) == 0 {
			continue // already matches
		}
		u := s.db.Game.Update().Where(entgame.ID(t.Id)).SetUpdateAt(s.now().UnixMilli())
		for _, col := range cols {
			switch col {
			case "name":
				u.SetName(t.Name)
			case "ven_key":
				u.SetVenKey(t.VenKey)
			case "ven_name":
				u.SetVenName(t.VenName)
			case "image":
				u.SetImage(t.Image)
			case "ven_game_id":
				u.SetVenGameID(t.VenGameId)
			case "cat_id":
				u.SetCatID(t.CatId)
			case "ven_id":
				u.SetVenID(t.VenId)
			case "group_id":
				u.SetGroupID(t.GroupId)
			case "chan_id":
				u.SetChanID(t.ChanId)
			}
		}
		n, err := u.Save(ctx)
		if err != nil {
			lg.Errorf("Update error|id=%d columns=%v err=%v", t.Id, cols, err)
			failures = append(failures, fmt.Sprintf("update:%d(%v)", t.Id, err))
			continue
		}
		if n == 0 { // a stale id must not look like success
			failures = append(failures, fmt.Sprintf("update:%d(no rows affected)", t.Id))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("applyGameUpdatePlan partial failure: %s", strings.Join(failures, ", "))
	}
	return nil
}
