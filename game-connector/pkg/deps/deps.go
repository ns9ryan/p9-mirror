// Package deps builds the gateway's shared dependencies: database, Redis, vendor config, wallet, the
// launcher registry and the sweepers. Both binaries (api and rpc) build one Deps; everything a handler or logic
// needs hangs off it, nothing is a package-level global.
package deps

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/adminauth"
	"oa.98ent.com/p9/game-connector/pkg/config"
	"oa.98ent.com/p9/game-connector/pkg/core/catalog"
	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
	"oa.98ent.com/p9/game-connector/pkg/infra/lock"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/id"
	"oa.98ent.com/p9/game-connector/pkg/vendors/atg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/awc"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betby"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betcore"
	"oa.98ent.com/p9/game-connector/pkg/vendors/bng"
	"oa.98ent.com/p9/game-connector/pkg/vendors/bsg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/btgaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/cfa88"
	"oa.98ent.com/p9/game-connector/pkg/vendors/cosmoplay"
	"oa.98ent.com/p9/game-connector/pkg/vendors/cp"
	"oa.98ent.com/p9/game-connector/pkg/vendors/cq9"
	"oa.98ent.com/p9/game-connector/pkg/vendors/dblive"
	"oa.98ent.com/p9/game-connector/pkg/vendors/digmaan"
	"oa.98ent.com/p9/game-connector/pkg/vendors/dragongaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/ezugi"
	"oa.98ent.com/p9/game-connector/pkg/vendors/fiveg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/gl"
	"oa.98ent.com/p9/game-connector/pkg/vendors/heibao"
	"oa.98ent.com/p9/game-connector/pkg/vendors/im"
	"oa.98ent.com/p9/game-connector/pkg/vendors/jdb"
	"oa.98ent.com/p9/game-connector/pkg/vendors/jili"
	"oa.98ent.com/p9/game-connector/pkg/vendors/ka"
	"oa.98ent.com/p9/game-connector/pkg/vendors/kiron"
	"oa.98ent.com/p9/game-connector/pkg/vendors/lucifergaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/luckoai"
	"oa.98ent.com/p9/game-connector/pkg/vendors/mtlive"
	"oa.98ent.com/p9/game-connector/pkg/vendors/pp"
	"oa.98ent.com/p9/game-connector/pkg/vendors/predix"
	"oa.98ent.com/p9/game-connector/pkg/vendors/relaxgaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/saba"
	"oa.98ent.com/p9/game-connector/pkg/vendors/sagaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/sevenstar"
	"oa.98ent.com/p9/game-connector/pkg/vendors/sg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/softswiss"
	"oa.98ent.com/p9/game-connector/pkg/vendors/spadegaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/spribe"
	"oa.98ent.com/p9/game-connector/pkg/vendors/tcg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/tfgaming"
	"oa.98ent.com/p9/game-connector/pkg/vendors/top"
	"oa.98ent.com/p9/game-connector/pkg/vendors/top10"
	"oa.98ent.com/p9/game-connector/pkg/vendors/twoj"
	"oa.98ent.com/p9/game-connector/pkg/vendors/v8poker"
	"oa.98ent.com/p9/game-connector/pkg/vendors/vg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/via"
	"oa.98ent.com/p9/game-connector/pkg/vendors/vivo"
	"oa.98ent.com/p9/game-connector/pkg/vendors/wc"
	"oa.98ent.com/p9/game-connector/pkg/vendors/win568"
	"oa.98ent.com/p9/game-connector/pkg/vendors/winfinity"
	"oa.98ent.com/p9/game-connector/pkg/vendors/wm"
	"oa.98ent.com/p9/game-connector/pkg/vendors/xpg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/zhifeng"

	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
)

// WalletService, walletTimeoutMs and walletAddr are unused until TODO(order-service) is done.
// WalletService is the etcd name game-vendor-service registers under.
const WalletService = "game-vendor-service"

// walletTimeoutMs bounds one wallet call. It is shorter than the 30s route timeout on purpose, so a
// slow or unreachable wallet surfaces as the vendor-format error from our own handler, not go-zero's 503.
const walletTimeoutMs = 25000

type Deps struct {
	Config            *config.Config
	VendorDB          *db.Vendor // ns9-game-vendor
	Redis             *redis.Redis
	VendorCfg         *vendorcfg.Store
	Catalog           *catalog.Catalog
	Orders            *orders.Store // wallet operation history: Redis + audit table
	HTTP              *http.Client  // shared by all vendor API calls
	Launch            *launch.Service
	BNG               *bng.State      // BNG launch sessions, round state and answers sent
	BSGSessions       *bsg.Sessions   // BSG launch sessions
	VGSessions        *vg.Sessions    // launch tokens issued to VG players
	Betcore           *betcore.Client // BETCORE Bearer token, public keys and accept calls
	BetcoreState      *betcore.State  // BETCORE refresh tokens, launched games and bet records
	TopKeys           *top.Keys       // TOP/Betby signing keys (etcd pem/)
	BetbyKeys         *top.Keys       // Betby signing keys (etcd pem/ec_private, pem/public_key)
	PPQueue           *sweep.Queue    // PP rounds with a bet and no result yet
	PPSessions        *pp.Sessions    // PP launch tokens
	TwoJQueue         *sweep.Queue    // 2J rounds with a bet and no payout yet
	TwoJRounds        *twoj.Rounds    // state of 2J rounds that were paid out
	BTGQueue          *sweep.Queue    // BTgaming bets waiting for their end
	WM                *wm.Store       // WM's settle and valid-turnover queues, and the valid amounts WM pushed
	VGQueue           *sweep.Queue    // settled VG bets waiting for their valid turnover
	ATGQueue          *sweep.Queue    // settled ATG bets waiting for their valid turnover
	BNGRounds         *sweep.Queue    // BNG rounds with a bet and no settle yet
	CFA88Store        *cfa88.Store    // CFA88 ticket data fetched from the tickets API
	CFA88Queues       cfa88.Queues    // CFA88 open tickets and tickets waiting for their valid bet
	Wallet            *wallet.Client  // game-vendor-service: balance and order calls
	Lock              *lock.Locker    // per-player wallet lock (shared with the legacy gateway)
	Flow              *walletflow.Flow
	Callback          *callback.Processor    // the shared callback money flow
	ID                *id.Generator          // snowflake ids for order bookkeeping
	CosmoplaySessions *cosmoplay.Sessions    // Cosmoplay launch tokens
	CQ9Queue          *sweep.Queue           // CQ9 rounds with a bet and no endround yet
	DBLiveStore       *dblive.Store          // DBLIVE bet data fetched from betHistoryRecord
	DBLiveQueues      dblive.Queues          // DBLIVE open bets and bets waiting for their valid bet
	Digmaan           *digmaan.State         // Digmaan launch tokens and the game each player launched
	DigmaanQueue      *sweep.Queue           // Digmaan tickets with a bet and no settlement yet
	DGGSessions       *dragongaming.Sessions // Dragon Gaming launch tokens
	DGGRounds         *sweep.Queue           // Dragon Gaming rounds with a Debit and no closing Credit yet
	EzugiState        *ezugi.State           // Ezugi launch / session tokens and pending rollbacks
	FiveGSessions     *fiveg.Sessions        // 5G access tokens
	IM                *im.Client             // IM key exchange
	IMState           *im.State              // IM session tokens
	IMQueue           *sweep.Queue           // IM ESports bets with no result yet
	JDB               *jdb.State             // JDB cancelled-bet and paid-settle markers
	JILI              *jili.State            // JILI launch tokens and table-game session state
	KATokens          *ka.Tokens             // KA launch tokens
	RelaxTokens       *relaxgaming.Tokens    // Relax Gaming (DCS) launch tokens
	RelaxPending      *relaxgaming.Pending   // Relax Gaming bets with a wager and no endWager / cancel yet, for the sweeper
	Kiron             *kiron.State           // Kiron sessions, OAuth token and early rollbacks
	KironRounds       *sweep.Queue           // Kiron rounds with a bet, for the sweeper
	LGState           *lucifergaming.State   // LUCIFERGAMING session tokens, vendor ids of bets, ATSUPACHI rounds
	LGQueue           *sweep.Queue           // LUCIFERGAMING bets with no result yet
	LuckoStore        *luckoai.Store         // LUCKOAI bet data fetched from transaction/latest
	LuckoQueues       luckoai.Queues         // LUCKOAI open bets and bets waiting for their valid bet
	MTLive            *mtlive.State          // MT Live round legs and the queue of rounds due
	PredixGuard       *predix.Guard          // Predix callback replay guard
	SabaState         *saba.State            // SABA ticket records
	SevenStar         *sevenstar.State       // open bets and order index of SevenStar
	AWCQueue          *sweep.Queue           // settled AWC bets waiting for their valid turnover
	AWC               *awc.State             // AWC cancels that arrived before their bet or tip
	SoftSwiss         *softswiss.State       // SoftSwiss rounds left open, and rollbacks that came before their bet
	SoftSwissIssues   softswiss.Issues       // free spins / chips / bonus grants made through the Issue route
	SpadeGaming       *spadegaming.State     // SpadeGaming cancels that arrived before their bet
	SGFishing         *sweep.Queue           // SpadeGaming fishing bets waiting for their valid turnover
	SpribeTokens      *spribe.Tokens         // Spribe launch tokens
	SpribeQueue       *sweep.Queue           // Spribe bets taken and not yet paid or rolled back
	TFGSessions       *tfgaming.Sessions     // TFGaming member tokens issued at launch
	Top10Sessions     *top10.Sessions        // TOP 10 session keys of the launches
	V8Poker           *v8poker.State         // V8 Poker bet slips, order links and the record cursor
	V8Queue           *sweep.Queue           // V8 Poker settled orders waiting for their valid bet
	Vivo              *vivo.State            // Vivo tokens, game sessions and rounds
	WCUsers           *wc.Users              // WHITECLIFF user ids and our accounts
	WCStore           *wc.Store              // WHITECLIFF bet data fetched from getRawData
	WCQueues          wc.Queues              // WHITECLIFF open bets and bets waiting for their valid bet
	Win568Queue       *sweep.Queue           // 568WIN bets waiting for their Settle or Cancel
	Winfinity         *winfinity.State       // Winfinity master sessions and open bets
	WinfinityKeys     *winfinity.Keys        // Winfinity callback public key (etcd pem/winfinity_public)

	VendorConfigs db.VendorConfigStore // back-office CRUD on t_vendor_config
	Admins        db.AdminFinder       // back-office admin accounts
	AdminAuth     *adminauth.Auth      // admin JWTs

	// Set by the api binary (api/internal/svc), nil in rpc: they come from api/internal/middleware.
	BoAuth    rest.Middleware // token check for back-office routes (middleware: BoAuth)
	ForceJSON rest.Middleware // named in the .api files (middleware: ForceJSON); goctl wires it into routes.go
}

// New opens every dependency. It returns an error instead of panicking so
// main can log which one failed.
func New(b config.Bootstrap, c *config.Config) (*Deps, error) {
	s := &Deps{Config: c}
	var err error

	if s.VendorDB, err = db.OpenVendor(c.Postgres[config.GameVendorDB]); err != nil {
		return nil, fmt.Errorf("postgres %s: %w", config.GameVendorDB, err)
	}

	rc, err := c.Redis.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("redis config: %w", err)
	}
	if s.Redis, err = openRedis(rc); err != nil {
		return nil, fmt.Errorf("redis: %w", err)
	}

	cacheTTL := func() int {
		if c.Cache == nil {
			return 0
		}
		v, _ := c.Cache.GetConfig()
		return v.UserExpired
	}
	vendorTTL := time.Duration(0) // 0 -> vendorcfg default (5m), same as the legacy code
	if c.Cache != nil {
		if v, err := c.Cache.GetConfig(); err == nil {
			vendorTTL = time.Duration(v.VendorConfigExpired) * time.Second
		}
	}
	s.VendorCfg = vendorcfg.New(vendorFinder(db.VendorConfigs{DB: s.VendorDB}), redisKV{s.Redis}, vendorTTL)

	s.Catalog = catalog.New(s.VendorDB, s.Redis)

	var ordOpt orders.Options
	if c.Cache != nil {
		if v, err := c.Cache.GetConfig(); err == nil {
			ordOpt = orders.Options{OrderTTL: time.Duration(v.WalletOrderExpired) * time.Second, MaxOrders: int64(v.MaxWalletOrderCount)}
		}
	}
	s.Orders = orders.New(s.Redis, s.VendorDB, ordOpt)
	// ponytail: one client for every vendor; split light/heavy pools (legacy http_client_hybrid) if a slow vendor starves the rest.
	s.HTTP = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		MaxIdleConns: 200, MaxIdleConnsPerHost: 50, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
	}}

	s.Launch = launch.New(currencyCache{r: s.Redis, ttl: cacheTTL})
	s.Launch.Register(xpg.Code, "XPG", xpg.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP)) // one line per vendor
	s.VGSessions = vg.NewSessions(redisKV{s.Redis})
	s.Betcore = betcore.NewClient(s.VendorCfg, s.HTTP)
	s.BetcoreState = betcore.NewState(s.Redis)
	s.BNG = bng.NewState(s.Redis)
	s.BSGSessions = bsg.NewSessions(redisKV{s.Redis})
	s.CosmoplaySessions = cosmoplay.NewSessions(redisKV{s.Redis})
	s.Digmaan = digmaan.NewState(s.Redis)
	s.DGGSessions = dragongaming.NewSessions(redisKV{s.Redis})
	s.EzugiState = ezugi.NewState(redisKV{s.Redis})
	s.FiveGSessions = fiveg.NewSessions(redisKV{s.Redis})
	s.IM = im.NewClient(s.VendorCfg, s.HTTP)
	s.IMState = im.NewState(s.Redis)
	s.IMQueue = sweep.NewQueue(s.Redis, "im")
	s.JDB = jdb.NewState(s.Redis)
	s.JILI = jili.NewState(redisKV{s.Redis})
	s.KATokens = ka.NewTokens(redisKV{s.Redis})
	s.RelaxTokens = relaxgaming.NewTokens(redisKV{s.Redis})
	s.RelaxPending = relaxgaming.NewPending(s.Redis, sweep.NewQueue(s.Redis, relaxgaming.QueueName))
	s.Kiron = kiron.NewState(redisKV{s.Redis})
	s.LGState = lucifergaming.NewState(s.Redis)
	s.LGQueue = sweep.NewQueue(s.Redis, "lucifergaming")
	s.MTLive = mtlive.NewState(s.Redis)
	s.PredixGuard = predix.NewGuard(s.Redis)
	s.SabaState = saba.NewState(s.Redis)
	s.SevenStar = sevenstar.NewState(s.Redis)
	s.SpadeGaming = spadegaming.NewState(s.Redis)
	s.SpribeQueue = sweep.NewQueue(s.Redis, spribe.QueueName)
	s.SpribeTokens = spribe.NewTokens(redisKV{s.Redis})
	s.TFGSessions = tfgaming.NewSessions(redisKV{s.Redis})
	s.Top10Sessions = top10.NewSessions(redisKV{s.Redis})
	s.Vivo = vivo.NewState(s.Redis)
	s.WCUsers = wc.NewUsers(redisKV{s.Redis})
	s.WinfinityKeys = winfinity.NewKeys(b.PemFetcher())
	s.Winfinity = winfinity.NewState(s.Redis)
	s.TopKeys = top.NewKeys(b.PemFetcher())
	s.BetbyKeys = betby.NewKeys(b.PemFetcher())
	s.ATGQueue = sweep.NewQueueKeys(s.Redis, atg.PendingKey, atg.CursorKey)
	s.DBLiveStore = dblive.NewStore(s.Redis)
	s.DBLiveQueues = dblive.NewQueues(s.Redis)
	s.LuckoStore = luckoai.NewStore(s.Redis)
	s.LuckoQueues = luckoai.NewQueues(s.Redis)
	s.VGQueue = sweep.NewQueueKeys(s.Redis, vg.PendingKey, vg.CursorKey)
	s.WM = wm.NewStore(s.Redis)
	s.BTGQueue = sweep.NewQueue(s.Redis, "btgaming")
	s.BNGRounds = sweep.NewQueue(s.Redis, bng.QueueName)
	s.CFA88Store = cfa88.NewStore(s.Redis)
	s.CFA88Queues = cfa88.NewQueues(s.Redis)
	s.CQ9Queue = sweep.NewQueue(s.Redis, cq9.QueueName)
	s.DigmaanQueue = sweep.NewQueue(s.Redis, digmaan.QueueName)
	s.DGGRounds = sweep.NewQueue(s.Redis, dragongaming.QueueName)
	s.KironRounds = sweep.NewQueueKeys(s.Redis, kiron.PendingKey, kiron.CursorKey)
	s.AWCQueue = sweep.NewQueueKeys(s.Redis, awc.PendingKey, awc.CursorKey)
	s.SGFishing = sweep.NewQueueKeys(s.Redis, spadegaming.PendingKey, spadegaming.CursorKey)
	s.V8Poker = v8poker.NewState(s.Redis)
	s.V8Queue = sweep.NewQueueKeys(s.Redis, v8poker.PendingKey, v8poker.CursorKey)
	s.WCStore = wc.NewStore(s.Redis)
	s.WCQueues = wc.NewQueues(s.Redis)
	s.Win568Queue = sweep.NewQueue(s.Redis, win568.QueueName)
	s.TwoJQueue = sweep.NewQueueKeys(s.Redis, twoj.PendingKey, twoj.CursorKey)
	s.TwoJRounds = twoj.NewRounds(s.Redis)
	s.PPQueue = sweep.NewQueueKeys(s.Redis, pp.PendingKey, pp.CursorKey)
	s.PPSessions = pp.NewSessions(s.Redis)
	s.Launch.Register(vg.Code, "VG", vg.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.VGSessions, s.HTTP))
	s.Launch.Register(cp.Code, "CP", cp.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(betcore.Code, "BETCORE", betcore.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.BetcoreState))
	s.Launch.Register(dblive.Code, "DBLIVE", dblive.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(gl.Code, "GL", gl.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(im.Code, "IM", im.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.IMState, s.HTTP))
	s.Launch.Register(lucifergaming.Code, "LUCIFERGAMING", lucifergaming.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, flowBalances{s}, s.LGState, s.HTTP))
	s.Launch.Register(luckoai.Code, "LUCKOAI", luckoai.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(saba.Code, "SABA", saba.NewLauncher(s.VendorCfg, saba.NewMembers(s.VendorDB), s.HTTP))
	s.Launch.Register(zhifeng.Code, "ZHIFENG", zhifeng.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(sg.Code, "SG", sg.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(bng.Code, "BNG", bng.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.BNG, s.HTTP))
	s.Launch.Register(bsg.Code, "BSG", bsg.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.BSGSessions, s.HTTP))
	s.Launch.Register(cfa88.Code, "CFA88", cfa88.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(cosmoplay.Code, "COSMOPLAY", cosmoplay.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.CosmoplaySessions))
	s.Launch.Register(cq9.WalletCode, "CQ9", cq9.NewLauncher(s.VendorCfg, s.HTTP))
	s.Launch.Register(digmaan.Code, "DIGMAAN", digmaan.NewLauncher(s.VendorCfg, s.Catalog, s.Digmaan, s.HTTP))
	s.Launch.Register(dragongaming.Code, "DRAGONGAMING", dragongaming.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.DGGSessions, s.HTTP))
	s.Launch.Register(ezugi.Code, "EZUGI", ezugi.NewLauncher(s.VendorCfg, s.Catalog, s.EzugiState))
	s.Launch.Register(fiveg.Code, "5G", fiveg.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.FiveGSessions))
	s.Launch.Register(heibao.Code, "HEIBAO", heibao.NewLauncher(s.VendorCfg, flowBalance{s}, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(jdb.Code, "RT775JDB", jdb.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(jili.Code, "S9JILI", jili.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.JILI, s.HTTP))
	s.Launch.Register(relaxgaming.Code, "RelaxGaming", relaxgaming.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.RelaxTokens, s.HTTP))
	s.Launch.Register(ka.Code, "KA", ka.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.KATokens))
	s.Launch.Register(kiron.Code, "KIRON", kiron.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.Kiron, s.HTTP))
	s.Launch.Register(mtlive.Code, "MTLIVE", mtlive.NewLauncher(s.VendorCfg, s.HTTP))
	s.Launch.Register(predix.Code, "PREDIX", predix.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(sagaming.Code, "SAGAMING", sagaming.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(sevenstar.Code, "SEVENSTAR", sevenstar.NewLauncher(s.VendorCfg, s.Catalog, sevenstarBalance{s}, s.HTTP))
	s.AWC = awc.NewState(s.Redis)
	s.SoftSwiss = softswiss.NewState(s.Redis, sweep.NewQueue(s.Redis, softswiss.QueueName))
	s.SoftSwissIssues = softswiss.NewIssueStore(s.VendorDB)
	s.Launch.Register(softswiss.Code, "SoftSwiss", softswiss.NewLauncher(s.VendorCfg, noProfiles{}, s.HTTP))
	s.Launch.Register(awc.Code, "AWC", awc.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(spadegaming.Code, "RT775SPADEGAMING", spadegaming.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(spribe.Code, "SPRIBE", spribe.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.SpribeTokens))
	s.Launch.Register(tcg.Code, "TCG", tcg.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(tfgaming.Code, "TFGAMING", tfgaming.NewLauncher(s.VendorCfg, s.TFGSessions, s.HTTP))
	s.Launch.Register(top10.Code, "TOP10", top10.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.Top10Sessions, s.HTTP))
	s.Launch.Register(v8poker.Code, "V8POKER", v8poker.NewLauncher(s.VendorCfg, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(via.Code, "VIA", via.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(vivo.Code, "VIVO", vivo.NewLauncher(s.VendorCfg, s.Vivo))
	s.Launch.Register(wc.Code, "WHITECLIFF", wc.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, wcBalance{s}, s.WCUsers, s.HTTP))
	s.Launch.Register(win568.Code, "568WIN", win568.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.HTTP))
	s.Launch.Register(winfinity.Code, "WINFINITY", winfinity.NewLauncher(s.VendorCfg, s.Winfinity, s.HTTP))
	s.Launch.Register(btgaming.Code, "BTGAMING", btgaming.NewLauncher(s.VendorCfg, s.HTTP))
	s.Launch.Register(pp.Code, "PP", pp.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, s.PPSessions, s.HTTP))
	s.Launch.Register(twoj.Code, "2J", twoj.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(wm.Code, "WM", wm.NewLauncher(s.VendorCfg, s.Catalog, s.HTTP))
	s.Launch.Register(atg.Code, "ATG", atg.NewLauncher(s.VendorCfg, s.Catalog, currencySource{rds: s.Redis, cfg: s.VendorCfg}, redisKV{s.Redis}, s.HTTP))

	// TODO(order-service): dial the v2 order service here once it is handed over (see internal/ledger/wallet).
	s.Wallet = wallet.New()

	rsc, err := c.Redsync.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("redsync config: %w", err)
	}
	s.Lock = lock.New(rsc, lock.Options{})

	s.VendorConfigs = db.VendorConfigs{DB: s.VendorDB}
	s.Admins = db.Admins{DB: s.VendorDB}
	s.AdminAuth = adminauth.New(func() adminauth.Settings {
		if c.Jwt == nil {
			return adminauth.Settings{} // not configured: every back-office request is refused
		}
		j, err := c.Jwt.GetConfig()
		if err != nil {
			return adminauth.Settings{}
		}
		return adminauth.Settings{Secret: j.Secret, ExpireHours: j.ExpireHours}
	}, redisBlacklist{s.Redis})
	if s.ID, err = id.FromEnv(); err != nil {
		return nil, err
	}
	s.Flow = walletflow.New(s.Wallet, s.Orders, s.Catalog, s.Lock,
		currencySource{rds: s.Redis, cfg: s.VendorCfg})
	s.Callback = callback.New(s.Flow, s.ID.String)
	return s, nil
}

// walletAddr is the fixed address of game-vendor-service, or "" to use discovery.
func walletAddr(c *config.Config) string {
	if a := os.Getenv("WALLET_SERVICE_ADDR"); a != "" {
		return a
	}
	if c.WalletService != nil {
		if v, err := c.WalletService.GetConfig(); err == nil {
			return v.Address
		}
	}
	return ""
}

// Sweepers are the background settlement sweepers, one per vendor whose legacy sweeper runs in production.
// They join the service group; each takes a cluster lock per tick, so running them on every instance is safe.
func (s *Deps) Sweepers() []service.Service {
	return []service.Service{
		sweep.NewRunner(btgaming.NewSource(s.VendorCfg, s.HTTP, s.BTGQueue, s.Orders), s.BTGQueue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(btgaming.SweepInterval), sweep.WithOverlap(btgaming.SweepOverlap)),
		sweep.NewRunner(pp.NewSource(s.VendorCfg, s.HTTP, s.PPQueue, s.Orders, s.Redis, s.ID.String), s.PPQueue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(pp.SweepInterval)),
		sweep.NewRunner(twoj.NewSource(s.VendorCfg, s.HTTP, s.TwoJQueue, s.Orders, s.Flow, s.TwoJRounds, s.ID.String), s.TwoJQueue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(twoj.SweepInterval)),
		wm.NewSweeper(s.WM, s.Flow, s.Orders, s.Lock, s.VendorCfg, s.HTTP, s.ID.String),
		sweep.NewRunner(vg.NewSource(s.VendorCfg, s.HTTP, s.VGQueue, s.Orders), s.VGQueue, s.Flow, s.Orders, s.Lock, sweep.WithInterval(vg.SweepInterval)),
		sweep.NewRunner(atg.NewSource(s.VendorCfg, s.HTTP), s.ATGQueue, s.Flow, s.Orders, s.Lock, sweep.WithInterval(atg.SweepInterval)),
		sweep.NewRunner(bng.NewSource(s.VendorCfg, s.HTTP, s.BNGRounds, s.Orders), s.BNGRounds, s.Flow, s.Orders, s.Lock, sweep.WithInterval(bng.SweepInterval)),
		sweep.NewRunner(cfa88.NewSettleSource(s.CFA88Store, s.CFA88Queues, s.Orders), s.CFA88Queues.Settle, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(cfa88.SettleTick), sweep.WithCurrency(cfa88.Currency)),
		cfa88.NewFetcher(s.VendorCfg, s.HTTP, s.CFA88Store, s.CFA88Queues, s.Orders, s.Lock),
		cfa88.NewVBSweeper(s.CFA88Store, s.CFA88Queues, s.Flow, s.Lock),
		sweep.NewRunner(cq9.NewSource(s.VendorCfg, s.HTTP, s.CQ9Queue, s.Orders), s.CQ9Queue, s.Flow, s.Orders, s.Lock, sweep.WithCurrency(cq9.Currency)),
		sweep.NewRunner(dblive.NewSettleSource(s.DBLiveStore, s.DBLiveQueues, s.Orders, s.ID.String), s.DBLiveQueues.Settle, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(dblive.SettleTick), sweep.WithCurrency(dblive.Currency)),
		dblive.NewFetcher(s.VendorCfg, s.HTTP, s.DBLiveStore, s.DBLiveQueues, s.Orders, s.Lock),
		dblive.NewVBSweeper(s.VendorCfg, s.DBLiveStore, s.DBLiveQueues, s.Flow, s.Orders, s.Lock),
		sweep.NewRunner(digmaan.NewSource(s.VendorCfg, s.HTTP, s.DigmaanQueue, s.Digmaan, s.Orders), s.DigmaanQueue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(digmaan.SweepInterval), sweep.WithOverlap(digmaan.SweepOverlap), sweep.WithCurrency("PHP")),
		dragongaming.NewSweeper(s.VendorCfg, s.HTTP, s.DGGRounds, s.Flow, s.Orders, s.Lock),
		sweep.NewRunner(im.NewSource(s.VendorCfg, s.HTTP, s.IMQueue, s.Orders), s.IMQueue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(im.SweepInterval), sweep.WithMaxAge(im.SweepMaxAge)),
		kiron.NewSweeper(s.VendorCfg, s.Kiron, s.HTTP, s.KironRounds, s.Flow, s.Orders, s.Lock, s.ID.String),
		lucifergaming.NewSweeper(lucifergaming.NewClient(s.VendorCfg, s.HTTP), s.LGState, s.LGQueue, s.Flow, s.Orders, s.Lock, lgCat(s), s.ID.String),
		sweep.NewRunner(luckoai.NewSettleSource(s.LuckoStore, s.LuckoQueues, s.Orders, s.ID.String), s.LuckoQueues.Settle, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(luckoai.SettleTick), sweep.WithCurrency(luckoai.Currency)),
		luckoai.NewFetcher(s.VendorCfg, s.HTTP, s.LuckoStore, s.LuckoQueues, s.Orders, s.Lock),
		luckoai.NewVBSweeper(s.LuckoStore, s.LuckoQueues, s.Flow, s.Orders, s.Lock),
		mtlive.NewSweeper(s.MTLive, s.Flow, s.Lock),
		relaxgaming.NewSweeper(s.VendorCfg, s.HTTP, s.RelaxPending, s.Flow, s.Orders, s.Lock, s.ID.String),
		softswiss.NewSweeper(s.SoftSwiss, s.Flow, s.Orders, s.Lock),
		sweep.NewRunner(awc.NewSource(s.AWC, s.AWCQueue), s.AWCQueue, s.Flow, s.Orders, s.Lock, sweep.WithInterval(awc.SweepInterval)),
		spadegaming.NewFetcher(s.VendorCfg, s.HTTP, s.SpadeGaming, s.Lock),
		spadegaming.NewSweeper(s.SpadeGaming, s.SGFishing, s.Flow, s.Orders, s.Lock),
		sweep.NewRunner(spribe.NewSource(s.SpribeQueue, s.Orders, s.ID.String), s.SpribeQueue, s.Flow, s.Orders, s.Lock, sweep.WithInterval(spribe.SweepInterval)),
		v8poker.NewFetcher(s.VendorCfg, s.HTTP, s.V8Poker, s.V8Queue, s.Orders, s.Lock),
		v8poker.NewSweeper(s.V8Poker, s.V8Queue, s.Flow, s.Lock),
		sweep.NewRunner(wc.NewSettleSource(s.WCStore, s.WCQueues, s.Orders, s.ID.String), s.WCQueues.Settle, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(wc.SettleTick), sweep.WithCurrency(wc.Currency)),
		wc.NewFetcher(s.VendorCfg, s.HTTP, s.WCUsers, s.WCStore, s.WCQueues, s.Orders, s.Lock),
		wc.NewVBSweeper(s.WCStore, s.WCQueues, s.Flow, s.Orders, s.Lock),
		sweep.NewRunner(win568.NewSource(s.VendorCfg, s.HTTP, s.Win568Queue, s.Orders), s.Win568Queue, s.Flow, s.Orders, s.Lock,
			sweep.WithInterval(win568.SweepInterval), sweep.WithOverlap(win568.SweepOverlap)),
	}
}

// flowBalances reads a player's balance for a launcher (the Flow is built after the launchers are registered).
type flowBalances struct{ s *Deps }

func (b flowBalances) Balance(ctx context.Context, username string) (float64, error) {
	r, err := b.s.Flow.BalanceOf(ctx, lucifergaming.ParentVenCode, username, "")
	if err != nil {
		return 0, err
	}
	return r.Yuan, nil
}

// lgCat looks up a LuciferGaming game's category (0 when unknown).
func lgCat(s *Deps) func(ctx context.Context, gameCode string) int64 {
	return func(ctx context.Context, gameCode string) int64 {
		cat, err := s.Catalog.GameCat(ctx, gameCode, lucifergaming.ParentVenCode)
		if err != nil {
			return 0
		}
		return cat
	}
}
