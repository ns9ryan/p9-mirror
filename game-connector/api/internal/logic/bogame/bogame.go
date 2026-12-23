// Package bogame is the back-office management of games (t_game): create, update, list, delete and the
// CSV-driven bulk update. Delete and the column list come from the shared wide-table engine
// (internal/logic/bowide); the rest has game-specific rules, kept from the legacy gateway.
package bogame

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	entgame "oa.98ent.com/p9/game-connector/ent/vendordb/game"
	"oa.98ent.com/p9/game-connector/pkg/bo"
	"oa.98ent.com/p9/game-connector/pkg/bowide"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"github.com/zeromicro/go-zero/core/logx"
)

type Service struct {
	db  *db.Vendor
	eng *bowide.Service
	now func() time.Time

	// checkHost refuses hosts a bulk-update URL must not reach; replaced in tests.
	checkHost func(ctx context.Context, host string) error
}

func New(db *db.Vendor) *Service {
	return &Service{db: db, eng: bowide.New(bowide.Game, db), now: time.Now, checkHost: publicHostOnly}
}

// CreateParam is the "param" of a create request.
type CreateParam struct {
	CatId, VenId                                                 int64
	VenName, VenGameCat, VenGameId, VenGameKey, VenGameName, Img string // Img = game_image_url
}

// UpdateParam is the "param" of an update request. GameId, when set, locates the row by id;
// otherwise VenGameKey does.
type UpdateParam struct {
	GameId                                                       int64
	Status                                                       int64
	VenName, VenGameCat, VenGameId, VenGameKey, VenGameName, Img string
}

// Create adds a game. For the LUCKOAI vendor the key is generated as "<cat>-<id>"; for every other
// vendor it is the key sent. The row's code and name both hold the vendor name, and ven_name holds the
// game's name: legacy conventions other services read.
func (s *Service) Create(ctx context.Context, p CreateParam) error {
	if p.VenGameCat == "" || p.VenName == "" || p.VenGameId == "" || p.VenGameName == "" {
		logx.WithContext(ctx).Errorf("CreateGameTable param invalid")
		return fmt.Errorf("CreateGameTable param invalid")
	}
	key := p.VenGameKey
	if p.VenName == "LUCKOAI" {
		key = p.VenGameCat + "-" + p.VenGameId
	}
	if err := validImageURL(p.Img); err != nil {
		return fmt.Errorf("Image checkout failed: %v", err)
	}
	exists, err := s.keyExists(ctx, key)
	if err != nil {
		return fmt.Errorf("CreateGame|%v", err)
	}
	if exists {
		return fmt.Errorf("game table exited")
	}
	if err := s.eng.Insert(ctx, map[string]any{
		"code": p.VenName, "ven_key": key, "name": p.VenName, "ven_name": p.VenGameName, "ven_game_id": p.VenGameId,
		"ven_game_cat": p.VenGameCat, "image": p.Img, "ven_id": p.VenId, "cat_id": p.CatId, "status": 1, "createAt": s.now().UnixMilli(),
	}); err != nil {
		return fmt.Errorf("register|%v", err)
	}
	return nil
}

func (s *Service) keyExists(ctx context.Context, key string) (bool, error) {
	return s.db.Game.Query().Where(entgame.VenKey(key)).Exist(ctx)
}

// Update changes a game found by id (when game_id is given) or by vendor key.
func (s *Service) Update(ctx context.Context, p UpdateParam) error {
	switch {
	case p.GameId != 0:
		return s.updateByID(ctx, p)
	case p.VenGameKey != "":
		return s.updateByKey(ctx, p)
	}
	return fmt.Errorf("ven_game_id or ven_game_key params invalid")
}

// setStr applies a non-empty field, as GORM's struct update did.
func setStr(v string, set func(string) *vendordb.GameUpdate) {
	if v != "" {
		set(v)
	}
}

func (s *Service) updateByKey(ctx context.Context, p UpdateParam) error {
	exists, err := s.keyExists(ctx, p.VenGameKey)
	if err != nil {
		return fmt.Errorf("CreateGame|%v", err)
	}
	if !exists {
		return fmt.Errorf("game table not exited")
	}
	if err := validImageURL(p.Img); err != nil {
		return fmt.Errorf("image checkout failed: %v", err)
	}
	u := s.db.Game.Update().Where(entgame.VenKey(p.VenGameKey)).SetUpdateAt(s.now().UnixMilli())
	setStr(p.VenName, u.SetName)
	setStr(p.VenGameName, u.SetVenName)
	setStr(p.VenGameId, u.SetVenGameID)
	setStr(p.VenGameCat, u.SetVenGameCat)
	setStr(p.VenGameKey, u.SetVenKey)
	setStr(p.Img, u.SetImage)
	return exec(ctx, u)
}

// updateByID: note that here name holds the game's name and ven_name the vendor's, the reverse of
// create and update-by-key. That is the legacy behavior and is kept so existing clients see no change.
func (s *Service) updateByID(ctx context.Context, p UpdateParam) error {
	if p.GameId < 1 {
		return fmt.Errorf("UpdateGameByGameId|req.Param.GameId < 1")
	}
	exists, err := s.db.Game.Query().Where(entgame.ID(p.GameId)).Exist(ctx)
	if err != nil {
		return fmt.Errorf("CreateGame|%v", err)
	}
	if !exists {
		return fmt.Errorf("game table not exited")
	}
	if err := validImageURL(p.Img); err != nil {
		return fmt.Errorf("Image checkout failed: %v", err)
	}
	u := s.db.Game.Update().Where(entgame.ID(p.GameId)).SetUpdateAt(s.now().UnixMilli())
	setStr(p.VenGameKey, u.SetVenKey) // only sent keys are written
	setStr(p.VenName, u.SetVenName)
	setStr(p.VenGameName, u.SetName)
	setStr(p.VenGameId, u.SetVenGameID)
	setStr(p.VenGameCat, u.SetVenGameCat)
	setStr(p.Img, u.SetImage)
	if p.Status != 0 {
		u.SetStatus(p.Status)
	}
	return exec(ctx, u)
}

// exec runs the update and, like the legacy code, reports failure unless exactly one row changed
// (the update has already been applied by then).
func exec(ctx context.Context, u *vendordb.GameUpdate) error {
	if n, err := u.Save(ctx); err != nil || n != 1 {
		return errors.New("update game fail")
	}
	return nil
}

// Delete archives and removes games by id (shared engine).
func (s *Service) Delete(ctx context.Context, ids []int64) error { return s.eng.Delete(ctx, ids) }

// List returns one page of games, newest first, in the shape the back-office screens expect.
func (s *Service) List(ctx context.Context, index, size int64) (*bo.Listing, error) {
	page, limit, offset := bo.Page(index, size)
	total, err := s.db.Game.Query().Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("GetGame|GetGameTablesWithPagination count fail: %v", err)
	}
	rows, err := s.db.Game.Query().Order(vendordb.Desc(entgame.FieldID)).Limit(int(limit)).Offset(int(offset)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("GetGame|GetGameTablesWithPagination query fail: %v", err)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		it := map[string]any{
			"id": r.ID, "cat_id": r.CatID, "ven_id": r.VenID,
			"ven_name": r.Code, "ven_game_name": r.VenName, "ven_game_key": r.VenKey,
			"ven_game_cat": r.VenGameCat, "ven_game_id": r.VenGameID,
			"ctime": r.CreateAt, "utime": r.UpdateAt,
		}
		if r.Image != "" { // omitted when empty, as before
			it["game_image_url"] = r.Image
		}
		if r.Status != 0 {
			it["status"] = r.Status
		}
		items = append(items, it)
	}
	return &bo.Listing{List: items, Count: int64(total), Page: page}, nil
}

// validImageURL accepts an empty value, or an http(s) URL whose path ends in an image extension.
// Messages are the legacy ones.
func validImageURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("图片链接格式无效: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("图片链接必须使用 http 或 https 协议，当前协议: %s", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("图片链接缺少域名")
	}
	exts := []string{".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".svg"}
	path := strings.ToLower(u.Path)
	for _, e := range exts {
		if strings.HasSuffix(path, e) {
			return nil
		}
	}
	return fmt.Errorf("图片链接必须包含有效的图片文件扩展名 (%s)", strings.Join(exts, ", "))
}
