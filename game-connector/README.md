# game-connector

The game vendor gateway rewritten on [go-zero](https://github.com/zeromicro/go-zero). It is the platform's front
door to third-party game vendors:

- **Player login / launch.** Turns a platform player into a vendor game URL (`POST /ns9/api/gvg/game-user/login`
  over HTTP, `user.GameUserService.LoginGame` over gRPC).
- **Vendor wallet callbacks.** The vendors call the gateway to read a balance, place a bet, settle or cancel; the
  gateway turns each call into wallet operations on `game-vendor-service` (gRPC).
- **Back office.** Token-protected admin routes for vendors, games, categories, groups, channels, vendor
  configs and partner game images (`/ns9/api/gvg/bo/...`).
- **Catalog for hq-bo.** `vendors.VendorGameService` (gRPC) serves the game/vendor catalog.

It replaces the Gin service `web_service/game-vendor-gateway` and does not import the private
`git.98ent.com/ns9/{common,protobuf}` modules. 

**Status:** a migration in progress; vendors are ported one by one. 

| Vendor | Launch | Wallet callbacks |
|---|---|---|
| XPG | yes | `/xpg/balance`, `/xpg/bet_result` |
| SG | yes | `/sg/balance`, `/sg/bet_result`, `/sg/end` |
| DG | – | `/dg/balance`, `/dg/debit`, `/dg/credit` |
| ATG | yes | `/atg/balance`, `/atg/betting`, `/atg/settlement`, `/atg/refund` |
| CP | yes | `/balance/get`, `/balance/transferInOut`, `/balance/transferOut`, `/balance/transferIn`, `/balance/cancelOut` |
| VG | yes | `/vg/balance`, `/vg/bet`, `/vg/win`, `/vg/cancel`, `/vg/resettle` |
| BTGaming | yes | `/btgaming/get_user_balance`, `/btgaming/transfer` (start / end / refund / reward) |
| 2J | yes | `/2j/balance/get`, `/2j/member/profile`, `/2j/order/transfer`, `/2j/order/batch_transfer`, `/2j/order/business` |
| PP (Pragmatic Play) | yes | `/pp/authenticate`, `/pp/balance`, `/pp/bet`, `/pp/result`, `/pp/bonusWin`, `/pp/jackpotWin`, `/pp/promoWin`, `/pp/adjustment`, `/pp/endRound`, `/pp/refund`, `/pp/session/expired` |
| BNG | yes | `POST /bng` (command in the body `name`: `login`, `getbalance`, `transaction`, `rollback`, `logout`; optional `Security-Hash` and IP allowlist) |
| BSG | yes | POST /bsg/wallet/balance, /withdraw, /deposit, /rollback |
| CFA88 | yes | `GET /balance` and `POST /transfer` (shared paths, told apart by the Host header `cfa88.vendor`; `/transfer` also serves `tfgaming.vendor`) |
| Cosmoplay | yes | `POST /auth-check`, `/bet-result`, `/win-result`, `/cancel-result` (bare paths, HS256 bearer token) |
| CQ9 | yes | `GET /cq9/player/check/:account`, `/cq9/transaction/balance/:account`; `POST /cq9/transaction/game/bet`, `endround`, `rollout`, `takeall`, `rollin`, `debit`, `credit`, `refund`, `bets`, `refunds`, `cancel`, `wins`, `amends`, `amend`, and `/cq9/transaction/user/payoff` (any other uri or method under `/cq9` gets CQ9's error body) |
| DBLive | yes | `/getBalance`, `/getBatchBalance`, `/betConfirm`, `/betCancel`, `/gamePayout`, `/activityPayout`, `/playerbetting`, `/activityRebate` (bare paths; body `{merchantCode, transferNo, params, signature}`) |
| Digmaan | yes | `POST /digmaan/get_balance`, `/bet`, `/cancel_bet` (each also with `.aspx`; form or JSON in, XML out), `GET /digmaan/launch` |
| Dragon Gaming | yes | POST /dragongaming/get_session, /get_balance, /debit, /credit, /refund |
| EZUGI | yes | `POST /ezugi/auth`, `/debit`, `/credit`, `/rollback`, `/getToken`, `/health` |
| 5G | yes | GET /api/authenticate, /logout, /getbalance, /bet, /result, /reward, /resultex |
| GL | yes | `POST /gl/transfer`, JSON field `method`: `accountBalance`, `betPlace`, `betReject`, `betWin`, `roundEnd` |
| Heibao | yes | `POST /heibao/transfer` (signed envelope: settlement `data`) |
| JDB | yes | `POST /jdb` (form field `x`: AES-encrypted call, operation in its `action`; optional IP allowlist) |
| JILI | yes | POST /jili/auth, /bet, /cancelBet, /sessionBet, /cancelSessionBet |
| KA Gaming | yes | POST /ka/start, /balance, /play, /credit, /revoke, /end |
| Kiron (QT) | yes | GET /kiron/accounts/:playerId/session, /balance; POST /kiron/transactions, /transactions/rollback, /bonus/rewards, /rewards |
| LuckoAI | yes | `/aigame/v1/wallet/balance`, `/aigame/v1/wallet/bet`, `/aigame/v1/wallet/payout` |
| MT Live | yes | POST /Balance, /Bet, /CancelBet, /BetResult, /ReBetResult, /Gift (root paths, DES-CBC "msg" form, text answers) |
| Predix | yes | POST /wallet/balance, /bet (shared, host predix.vendor); /wallet/cancel, /cashout, /settle, /batch_settle, /batch_void |
| Relax Gaming (DCS) | yes | POST /relaxgaming/login, /getBalance, /wager, /cancelWager, /appendWager, /endWager, /freeSpinResult, /promoPayout (signed JSON, always HTTP 200 `{code,msg,data}`); GET /relaxgaming/health (unsigned) |
| SA Gaming | yes | POST /GetUserBalance, /PlaceBet, /PlayerWin, /PlayerLost, /PlaceBetCancel, /BalanceAdjustment (root paths, XML answers) |
| SevenStar | yes | POST /sevenstar/transfer |
| SoftSwiss | yes | `/softsiwss/v2/a8r_casino.` + `Round/BetWin`, `Round/Finish`, `Round/Rollback`, `Player/Balance`, `Freespins/Finish`, `Freechips/Finish`, `Bonus/Finish`, `Promo/Win`, `Promo/Bet`, `Promo/Prize`, `Promo/Rollback`; platform-side `Issue`, `Cancel` (the prefix keeps the legacy typo) |
| AWC | yes | `POST /awc/transfer`, form fields `key` and `message`; `message.action`: `getBalance`, `bet`, `cancelBet`, `adjustBet`, `voidBet`, `unvoidBet`, `settle`, `unsettle`, `voidSettle`, `unvoidSettle`, `betNSettle`, `cancelBetNSettle`, `freeSpin`, `give`, `resettle`, `refund`, `tip`, `cancelTip` |
| SpadeGaming | yes | `POST /spadegaming` (operation in the `API` header, md5 `Digest`: `getBalance`, `transfer`) |
| Spribe | yes | POST /spribe/auth, /info, /withdraw, /deposit, /rollback, /playerNotificationCallback |
| TCG | yes | POST /tcg/ (every method in the encrypted params) |
| TFGaming | yes | `GET /wallet`, `POST /transfer` (shared path, Host header `tfgaming.vendor`), `POST /rollback`, `POST /token/validate` |
| TOP 10 | yes | POST /top10/getBalance, /bet, /settle, /cancel, /betNSettle, /cancelBetNSettle, /transferIn, /transferOut, /freegame, /roundresult, /batchBet, /batchSettle, /batchCancel, /gift |
| V8 Poker | yes | GET /v8poker/seamlesswallet (the sub-command is "s" inside the encrypted param) |
| ViA | yes | `GET /balance/player`, `POST /v2/balance/change` (bare paths) |
| Vivo | yes | GET and POST /vivo/authenticate, /changeBalance, /getStatus, /getBalance (GET answers XML, POST JSON) |
| WHITECLIFF | yes | POST /balance, /debit, /credit, /bonus, /resettle (root paths) |
| 568WIN | yes | `POST /568win/GetBalance`, `/Deduct`, `/Settle`, `/Rollback`, `/Cancel`, `/Bonus`, `/GetBetStatus`, `/ReturnStake` |
| Winfinity | yes | POST /winfinity/ (the body is an RS256 JWT) |
| Zhifeng | yes | `/wallet/balance`, `/wallet/bet`, `/wallet/bet_result`, `/wallet/rollback`, `/wallet/adjustment`, `/wallet/bet_debit`, `/wallet/bet_credit` (shared paths, told apart by the Host header `zhifeng.vendor`); `/sports/bet`, `/sports/update-bet`, `/sports/refund`, `/sports/settled`, `/sports/resettle`, `/sports/adjustment` |
| WM | yes | `POST /wm/transfer` (and `POST /` on host `wm.vendor`), form field `cmd`: `CallBalance`, `PointInout`, `TimeoutBetReturn`, `SendMemberReport` |
| TOP | – | `/bet/make`, `/bet/commit`, `/bet/settlement`, `/bet/refund`, `/bet/win`, `/bet/lost`, `/bet/discard`, `/bet/rollback`, `GET /balance`, `GET /ping` |
| Betby | – | same paths as TOP, told apart by the Host header (`betby.vendor`); player token: `POST /ns9/api/gvg/game-user/token/betby` |
| BETCORE | yes | `POST /tvbet/users/auth`, `/users/data`, `/payments/make`, `/payments/make-list`, `/payments/info`, `/payments/close`, `/rollbacks/make`, `/cashback-payments/make` (RS256 JWT bodies; results reported to BETCORE) |
| IM | yes | `POST /im/GetBalance`, `/PlaceBet`, `/SettleBet`, `/Refund`, `/FreeRoundPlaceBet`, `/FreeRoundWinResult`, `/FreezeWithdrawal`, `/GetApproval` (also under `/im/S9/imapi`); key exchange `GET /im/GetKey`, `POST /im/KeyAuth` |
| LuciferGaming | yes | shared `/wallet/*` paths (by host `lucifergaming.vendor`): `balance`, `bet`, `bet_result`, `rollback`, `adjustment`, `batch_operation`, `batch_operations` |
| SABA | yes | `POST /saba/getbalance`, `/adjustbalance`, `/placebet`, `/confirmbet`, `/cancelbet`, `/placebetparlay`, `/confirmbetparlay`, `/settle`, `/resettle`, `/unsettle`, `/placebet3rd`, `/confirmbet3rd`, `/placebetent`, `/settleent`, `/cancelbetent`, `/getticketinfo` (envelope `{key, message}`, gzip accepted) |

About 32 more vendors are still on the legacy gateway.
About 31 more vendors are still on the legacy gateway.

## Run

Requirements: Go (see `go.mod`), a reachable etcd, PostgreSQL and Redis (their addresses are in etcd).

The gateway is two binaries built from this repo, like the other platform services (`api/` and `rpc/`, each with
`-f etc/game_connector.yaml`):

```bash
# REST: vendor callbacks, player routes, back office, settlement sweepers (port 8080)
ETCD_ENDPOINTS=127.0.0.1:2379 ETCD_CONFIG_KEY=//game-connector go run ./api -f api/etc/game_connector.yaml
# gRPC: hq-bo catalog pulls, game-user-service game launch (port 8081)
ETCD_ENDPOINTS=127.0.0.1:2379 ETCD_CONFIG_KEY=//game-connector go run ./rpc -f rpc/etc/game_connector.yaml
```

(`//` is for Git Bash, which rewrites a leading `/`; the leading slashes are normalized, so `/game-connector`
works in other shells.)

Each yaml holds only the listener (`Name`, `Host`/`Port` or `ListenOn`, `Mode`, `Timeout`) and `ConfigCenter`
(where etcd is). Everything else is still in etcd. `ETCD_ENDPOINTS` / `ETCD_CONFIG_KEY`, when set, override
`ConfigCenter`, so a deployment that only sets the env vars keeps working. Only the api runs the sweepers.

Docker: `make docker` builds `game-connector-api` and `game-connector-rpc` (`Dockerfile-api`,
`Dockerfile-rpc`); `deploy/docker/` has a compose file and sample yamls.

Check it is up: `curl localhost:8080/ready` answers `ready`.

### Environment variables

Only these come from the environment (and the two yamls); everything else is in etcd or the database.

| Variable | Meaning |
|---|---|
| `ETCD_ENDPOINTS` | etcd addresses, comma separated. Overrides `ConfigCenter.Hosts` in the yaml; one of the two is required. |
| `ETCD_CONFIG_KEY` | Key prefix of the settings, default `/game-connector`. Overrides `ConfigCenter.Key`. |
| `ETCD_USER`, `ETCD_PASS` | etcd account and password, when etcd auth is on. Override `ConfigCenter.User` / `ConfigCenter.Pass`. |
| `ETCD_NAMESPACE` | Service discovery namespace, default `discovery`. |
| `SNOWFLAKE_NODE_ID` | Unique id of this instance (default 5). Must differ from the legacy gateway when both run. |
| `WALLET_SERVICE_ADDR` | `host:port` of game-vendor-service for local runs; overrides etcd. |
| `ADVERTISE_HOST`, `ADVERTISE_PORT` | When both are set, register this gateway's gRPC address in etcd discovery. Off by default so a dev instance never joins the rotation. |
| `SERVICE_NAME`, `ETCD_REGISTER_TTL` | Name (default `game-connector`) and lease seconds for that registration. |

## Configuration

Settings are etcd keys under `<ETCD_CONFIG_KEY>/...`, hot-reloaded, with the same names and formats as the legacy
gateway (YAML or JSON values):

| Key | Required | Content |
|---|---|---|
| `app` | yes | `app_name`, `version`, `port`, `run_mode` (`dev` or other), `check_ip` |
| `redis` | yes | the gateway's own Redis (`rhost`, `rport`, `rdb`, `passwd`, `poolsize`) |
| `redsync` | yes | the platform Redis the player lock lives on (`addr`, `password`, `db`, `pool_size`) |
| `postgres` | yes | the `ns9-game-vendor` connection (`dsn` as a `postgres://` URL, pool settings, `migrate`) |
| `cache` | no | cache TTLs and limits (defaults match the legacy ones) |
| `grpc/server` | no | no longer read: the rpc yaml owns the listener (`ListenOn`, `Timeout`, `KeepAliveTime`, `MaxReceiveSize`, ...) |
| `grpc/wallet_service` | no | `address` of game-vendor-service (what the legacy gateway dialed); without it, etcd discovery is used |
| `jwt` | for back office | `secret`, `expire_hours`. Without it every back-office route answers 401 |
| `pem/top_ec_private`, `pem/top_public_key` | for TOP | PEM keys (not config values) |
| (service) `ip-geo-service` | for token routes | found through etcd discovery; asked for the country of the caller. If it is down, players are let in |
| `pem/ec_private`, `pem/public_key` | for Betby | PEM keys (Betby's own names) |

**Vendor credentials** (API URLs, keys, merchant ids) are not in etcd: they are rows of `t_vendor_config` in
`ns9-game-vendor`, read through a Redis cache (`vendor:config:<code>`), and are edited from the back office.

### Database

The tables are defined with [ent](https://entgo.io) in `ent/vendordb/schema` (`ns9-game-vendor`) and
After editing a schema run `go generate ./ent/...`. A database is created or altered
only when its settings have `migrate: true` (default off), or by hand with `go run ./cmd/migrate` (same
environment variables as the gateway).

**Seed data.** `go run ./cmd/migrate -seed` creates the tables and loads the Go seed in `seed/`
(`data_games.go`, `data_catalog.go`), inserted through ent. Only PostgreSQL and the etcd `<prefix>/postgres` key are needed. It is the game catalog and the vendor
code mappings (10 tables: `t_game`, `t_game_category`, `t_game_channel`, `t_game_group`, `t_vendor`,
`t_vendor_curr|device|lang` and the two non-empty `_deleted` archives; 14,844 games, taken on 2026-12-14). It does **not** hold vendor
credentials (`t_vendor_config`), the admin login (`t_user`), player data (`t_vendor_member`, `t_softswiss_extra`) or order
history (`t_game_order_track`); create the vendor config rows and the first admin account by
hand. Ids are kept and the id sequences moved past them; a row whose id already exists is skipped, so it can be repeated.
To change the seed, edit the `data_*.go` files. `make
build-linux` also builds `game_connector_migrate` for a server without Go.


## API

The HTTP contract is in `api/desc/*.api` (go-zero API spec, `api/desc/main.api` imports the rest):

- `api/desc/main.api`: player login, `/ready`. `api/desc/vendors/betby.api`: the Betby token route.
- `api/bo/*.api`: back office. Every route is `POST` with the body `{code, action, param, credential:{token}, condition}`.
  Success is `{code:1, msg, data}` (lists: `{code, msg, list, count, condition}`); failures are HTTP 500
  `{code, msg, data:null}`; a missing or invalid token is HTTP 401.
- `api/vendors/*.api`: one file per vendor with that vendor's callback routes and reply shapes. Vendors dictate
  their own paths and bodies, so these answer in each vendor's format, not a common envelope.

The gRPC contracts are in `rpc/proto/` (copies of the owners' `.proto` files; only `go_package` differs):
`rpc/proto` is what this gateway serves. Services it calls are to be imported from their own repos.

### Examples

```bash
# Launch a game for a player
curl -s localhost:8080/ns9/api/gvg/game-user/login -H 'Content-Type: application/json' -d '{
  "action": 1,
  "param": {"ven_code": "XPG", "user_id": "7", "username": "user7", "currency": "USD", "device_type": 1, "language": "en", "game_ven_key": "3"},
  "credential": {"uid": 7, "pid": 1, "token": "<player token>"}}'

# A wallet callback, as XPG would send it
curl -s localhost:8080/xpg/balance -H 'Content-Type: application/json' -d '{"account":"user7","merchant_id":1}'

# gRPC (grpcurl): launch from game-user-service's side, and the catalog from hq-bo's side
grpcurl -plaintext -d '{"param":{"ven_code":"XPG","user_id":"7","device_type":1}}' localhost:8081 user.GameUserService/LoginGame
grpcurl -plaintext -d '{}' localhost:8081 vendors.VendorGameService/GetGameCategory
```

## Wallet is not connected

**TODO(order-service):** `pkg/ledger/wallet` is a stub. Every balance, bet, settle, cancel and sweeper call fails with
`order service not connected yet`. It will be implemented on the RPC package of the v2 order service (订单服) once
that repo is handed over; until then `WALLET_SERVICE_ADDR` and `grpc/wallet_service` have no effect.

## Changes needed in other services

Team rule: each service owns its ent schema and reads other services' data through their RPCs. The gateway has **no
`ns9` access any more**, so everything below is **missing until the other service provides it** (not started there,
unless noted). "Before" describes what the gateway did; the legacy gateway is the reference code.

### 1. game-user-service: player check before launch

The gateway now only requires a numeric `user_id`. **Anyone who can reach its login can launch for any player.**
Before calling `LoginGame`, check:

| Check (`t_game_user`) | Reply before |
|---|---|
| the lookup fails | `Database error` |
| no such user | `Username not found` |
| `game_status != 1` | `User is banned from bets` |

The gateway also needs:
- `currency` **in the `LoginGame` request**: it is cached as Redis `usercurr_<id>` and read by wallet callbacks.
- SoftSwiss profile (email, real name, nickname, birth date, create time, currency) by RPC. SoftSwiss launch fails
  until it exists.

Balance is not part of this check today; it comes from game-vendor-service.

### 2. game-user-service: country blocking for vendor tokens

Before: the gateway checked this on `POST token/betby`; it no longer does. Its old code noted that game-user-service
already applies the same rule on `game/enter` (not verified).

- Rule: `t_game_vendor.settings` holds `blocked_countries` and `allowed_countries` (a JSON array, or a string holding
  one). Refused if the country is on the block list, or an allow list exists and the country is not on it. Country
  codes ignore case.
- The country comes from ip-geo-service using the **player's** IP. If the lookup fails, the player is let in.
- A refusal answered code `10007`, `region restricted`.

### 3. game-user-service: suggested games

Before: offered (up to 5, as `suggested_games`) when a Betby token was refused or failed.

- Needs a partner id; without one, nothing is suggested.
- Same category as the partner's game of the refused vendor, a different vendor and game.
- Category, vendor, group, channel and game must all be switched on, both globally and for the partner.
- Vendors refused in the player's country are left out.
- Highest `weight` first. Reply fields: game_id, group_id, cat_id, ven_id, chan_id, load_type, code, name, image, names,
  images, weight, status, fresh, popular, suggested, extra, maintain, favourite, online_count.

### 4. game-user-service: call the sports token RPC

Done in the gateway: `user.GameUserService/GetSportsToken` `{ven_code: "BETBY", user_id}` returns
`{code, message, token, brand_id}`, with the same codes as `LoginGame`. **The RPC checks nothing about the player**:
do items 1 and 2 first, and add item 3 to your own reply. `POST token/betby` stays for testing and checks
nothing either: do not expose it to players.

```bash
grpcurl -plaintext -d '{"ven_code":"BETBY","user_id":"7"}' localhost:8081 user.GameUserService/GetSportsToken
```

### 5. Platform protobuf repo

Add `GetSportsToken`, `SportsTokenRequest` and `SportsTokenReply` from `rpc/proto/user.proto`.

### 6. Service that owns partner games: custom image RPC

Removed from the gateway (route `bo/partner-game/custom-image`). The owner of `t_partner_game` (to be confirmed)
needs RPCs that:
- list rows for given partners (optionally vendors) still on the shared image (`custom_image = 2`) whose image is
  `http(s)://<host>/assets/...` and not already under `/assets/<partner_id>/`;
- set the new image (`/assets/<partner_id>/...`) and `custom_image = 1`, only for rows still on the shared image;
- clear its partner game cache.

Also: batch size at most 500, a dry run, and an optional HEAD check that the new files exist before writing.

### Later

Currency, language and device are to be redesigned. **Until then vendor code translation is off**: every launch uses
the vendor's default currency, language and device code; gRPC `GetVendorCurr|Device|Lang` answer an error; the back
office mapping lists show an empty name.

## To handle after every vendor is tested

Found while moving vendors onto the shared callback flow (`pkg/ledger/callback`) and checking v1's latest rules
(`web_service/game-vendor-gateway/.claude`: `CLAUDE.md`, `logging.md`, `skills/new-vendor/SKILL.md`). Do these once
the migration is done, one at a time.

1. **CFA88 hedge valid bet.** v1 (`cfa88-hedge-validbet.md`) groups a player's tickets by fight
   (`arena_code|match_day_code|fight_number`) and confirms `|banker - player|` as the valid bet: 0 for a refund,
   0 on both sides when fully hedged, proportional on the larger side for a partial hedge, the full stake otherwise,
   and `FightID` falls back to the ticket id when the fields are absent. The confirm waits 10 s after the newest ticket of the
   fight. v2's sweeper (`pkg/vendors/cfa88/sweep.go`) confirms the full stake per ticket, so a player who bets
   both sides is over-counted.
2. **Failure rows on every failed wallet call.** The v1 skill requires an audit row (`ErrorReason: "<Call> failed: <err>"`)
   for each failed `CreateOrder/SettleOrder/RollbackOrder/CancelOrder`. In v2 only DG, cosmoplay, GL, luckoai and CFA88 write
   one (`Event.FailRow`). Set `FailRow` for the other migrated vendors (CP, VG, XPG, SG, tfgaming, KA) and update their
   golden files. The duplicate check ignores these rows, so a retry still runs.
3. **ConfirmValid after every cancel.** The skill says to confirm valid `0` after every successful settle and every
   successful cancel. Migrated vendors keep each vendor's old behaviour; check each one against the rule.
4. **Insufficient balance from the wallet.** The v1 wallet returns it as plain text ("rpc error ... insufficient
   balance"), not as `BALANCE_INSUFFICIENT`, so `walletflow.IsInsufficientBalance` misses it and the vendor answers its
   generic bet failure code. Confirm the v2 order service returns the coded error.
5. **Resettle.** Confirm with the order-service team that Resettle adds the delta (what v1 does). VIA's `VOID_CANCEL`
   with `Payout: 0` is a no-op there.
6. **SG duplicate check.** `tag_id` is not unique per bet (18 of 466 real requests); `trade_no` would be the key.
   Waiting for the owner.
7. **KA revoke of a lost play** (win 0) rolls the order back to open without returning the stake. Same as v1; check
   what KA expects.
8. **Logging levels** follow v1's policy (`logging.md`): insufficient balance INFO; wallet business error on
   settle/cancel/rollback WARN (go-zero has no WARN, `logx.Slowf` is used); transport failure ERROR; `ConfirmValid`
   failure WARN with no alert; a failed enqueue for a sweeper ERROR. Vendor code outside `callback` still has some
   INFO/ERROR choices to align (for example the CFA88 and AWC enqueue failures log at INFO).

## How it is built

```
api/                  the REST binary (go run ./api -f api/etc/game_connector.yaml)
  desc/               API spec (main.api imports bo/ and vendors/)
  etc/                yaml: listener + ConfigCenter
  internal/
    config svc        the api yaml; ServiceContext (an alias of pkg/deps.Deps plus the api middleware)
    handler logic     REST handlers (thin) and the logic behind them; handler/vendorhttp is the one shape
                      all vendor callbacks use, handler/hostroute serves paths several vendors share
    types middleware  generated request types; HTTP middleware
rpc/                  the gRPC binary (go run ./rpc -f rpc/etc/game_connector.yaml)
  proto/ pb/          contracts (vendors.VendorGameService, user.GameUserService) and generated code
  client/             goctl clients (for callers in this repo's style)
  internal/
    config svc        the rpc yaml; ServiceContext (shared Deps + catalog reader + sports token signer)
    server logic      goctl server adapters (DO NOT EDIT) and the logic behind each method
    hqsync            reads the catalog tables for hq-bo
pkg/                  shared by both binaries
  deps                builds every dependency (db, redis, wallet, launchers, sweepers) once per process
  config              etcd settings and the bootstrap (yaml ConfigCenter / env)
  vendors/<vendor>    what is specific to one vendor: config, signing, launcher, sweeper
  core/               launch (player login: one registry, one Launcher per vendor), sweep (generic settlement
                      sweeper), catalog, vendorcfg
  ledger/             walletflow (the wallet sequence every callback shares), wallet (wallet service client),
                      orders (bet history: Redis + audit table)
  infra/              db, lock (per-player), discovery
  util/               crypto, currency, id, money, timeutil, validbet
  adminauth bo        back-office auth and response envelope; bowide (table-spec CRUD, also read by hqsync)
ent/                  database schemas and the generated ent clients, one per database
cmd/migrate           creates the tables
Makefile, Dockerfile-api, Dockerfile-rpc, deploy/docker/
```

To port a vendor: write `api/desc/vendors/<v>.api`, then `pkg/vendors/<v>` (config, signing, launcher),
`api/internal/logic/<v>` and `api/internal/handler/<v>`, and add one `Register` line in `pkg/deps`. Look at `sg` for
the smallest example and `vg` or `top` for signed, stateful ones.

### Regenerating code

- **REST routes and types:** after editing `api/desc/*.api`, run `make api`. It validates the spec, generates into
  `api/.goctl-tmp` and copies only `routes.go` and `types.go` (goctl would overwrite `api/internal/config` and
  `api/internal/svc`, which are hand-written). Handlers and logic are written by hand.
- **Protobuf:** needs `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc` on PATH. `make rpc` runs protoc on
  `rpc/proto/*.proto` into `rpc/pb` (committed, so protoc is only needed when a `.proto` changes). The goctl
  server and client adapters (`rpc/internal/server`, `rpc/client`) only change when a method is added: run
  `goctl rpc protoc <file>.proto --zrpc_out=../.goctl-tmp --go_out=../.goctl-tmp/pbout --go-grpc_out=../.goctl-tmp/pbout --go_opt=module=oa.98ent.com/p9/game-connector --go-grpc_opt=module=oa.98ent.com/p9/game-connector --module=oa.98ent.com/p9/game-connector -I . --multiple --style go_zero`
  from `rpc/proto`, copy the new logic file, then in the copies replace `rpc/.goctl-tmp/pbout/rpc/pb/` and
  `rpc/.goctl-tmp/` by `rpc/pb/` and `rpc/`, and the `vendorgame_vendorgame.`/`gatewayuser_gatewayuser.` aliases by the
  package names; delete `rpc/.goctl-tmp`.

## Operating notes

- The legacy and the v2 gateway can run side by side only on different ports (`app.port`) and different
  `SNOWFLAKE_NODE_ID`s; they share the Redis keys and the player lock on purpose.
- Error codes and HTTP statuses follow each vendor's own contract; they are documented next to the routes in
  `api/vendors/*.api`.
# game-connector
