// Package config loads the gateway's own settings from etcd.
//
// Bootstrap is the etcd location: the yaml's ConfigCenter block, or the two env vars the legacy service used
// (ETCD_ENDPOINTS, ETCD_CONFIG_KEY, ETCD_USER, ETCD_PASS), which win when set. Every other setting lives under <ETCD_CONFIG_KEY>/<name>, with the
// same key names and YAML/JSON values as before, so existing etcd data keeps working.
// Vendor credentials are NOT here: they come from the database (pkg/core/vendorcfg).
package config

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	configurator "github.com/zeromicro/go-zero/core/configcenter"
	"github.com/zeromicro/go-zero/core/configcenter/subscriber"
	"github.com/zeromicro/go-zero/core/logx"
	clientv3 "go.etcd.io/etcd/client/v3"
	"gopkg.in/yaml.v3"
)

const defaultKey = "/game-connector"

// Bootstrap is what the process needs to find etcd.
type Bootstrap struct {
	Hosts []string
	Key   string // key prefix, e.g. /game-connector
	User  string // etcd account; empty when etcd auth is off
	Pass  string
}

// Etcd is the client config for everything that talks to etcd directly.
func (b Bootstrap) Etcd() clientv3.Config {
	return clientv3.Config{Endpoints: b.Hosts, Username: b.User, Password: b.Pass, DialTimeout: 3 * time.Second}
}

// BootstrapFromEnv is BootstrapFrom with no yaml values: ETCD_ENDPOINTS is then required.
func BootstrapFromEnv() (Bootstrap, error) { return ConfigCenter{}.Bootstrap() }

// BootstrapFrom takes the etcd location from the service yaml (ConfigCenter.Hosts / .Key). ETCD_ENDPOINTS and
// ETCD_CONFIG_KEY, when set, override the yaml, so existing deployments that only set the env vars keep working.
func BootstrapFrom(yamlHosts []string, yamlKey string) (Bootstrap, error) {
	hosts, key := yamlHosts, yamlKey
	if env := os.Getenv("ETCD_ENDPOINTS"); strings.TrimSpace(env) != "" {
		hosts = strings.Split(env, ",")
	}
	if env := os.Getenv("ETCD_CONFIG_KEY"); env != "" {
		key = env
	}
	var clean []string
	for _, h := range hosts {
		if h = strings.TrimSpace(h); h != "" {
			clean = append(clean, h)
		}
	}
	if len(clean) == 0 {
		return Bootstrap{}, fmt.Errorf("etcd hosts are required (ConfigCenter.Hosts in the yaml or ETCD_ENDPOINTS)")
	}
	// Git Bash turns "/x" into a Windows path and people work around it with "//x": accept both by
	// keeping exactly one leading slash.
	key = strings.TrimRight(key, "/")
	if key = strings.TrimLeft(key, "/"); key == "" {
		key = strings.TrimPrefix(defaultKey, "/")
	}
	return Bootstrap{Hosts: clean, Key: "/" + key}, nil
}

// ConfigCenter is the yaml block that says where the etcd config center is. It is not called Etcd because
// zrpc.RpcServerConf already has an Etcd field (zrpc's own service registration).
type ConfigCenter struct {
	Hosts []string `json:",optional"`
	Key   string   `json:",optional"`
	User  string   `json:",optional"`
	Pass  string   `json:",optional"`
}

// Bootstrap resolves the block together with the env overrides.
func (c ConfigCenter) Bootstrap() (Bootstrap, error) {
	b, err := BootstrapFrom(c.Hosts, c.Key)
	if err != nil {
		return b, err
	}
	b.User, b.Pass = c.User, c.Pass
	if v := os.Getenv("ETCD_USER"); v != "" {
		b.User = v
	}
	if v := os.Getenv("ETCD_PASS"); v != "" {
		b.Pass = v
	}
	return b, nil
}

// App is <prefix>/app.
type App struct {
	AppName string `json:"app_name,optional"`
	Version string `json:"version,optional"`
	Port    int    `json:"port"`
	RunMode string `json:"run_mode,default=release"`
	CheckIp int    `json:"check_ip,default=1"` // 1 = check vendor IPs, 2 = off
}

// Redis is <prefix>/redis.
type Redis struct {
	Host     string `json:"rhost"`
	Port     int    `json:"rport"`
	DB       int    `json:"rdb,optional"`
	Password string `json:"passwd,optional"`
	PoolSize int    `json:"poolsize,optional"`
	TLS      bool   `json:"tls,optional"`
}

// Redsync is <prefix>/redsync: the Redis the platform's distributed locks live on. It is a
// separate setting from <prefix>/redis (often a different DB), and old and new gateway must lock
// on the same one to exclude each other.
type Redsync struct {
	Addr     string `json:"addr"`
	Username string `json:"username,optional"`
	Password string `json:"password,optional"`
	PoolSize int    `json:"pool_size,optional"`
	DB       int    `json:"db,optional"`
	TLS      bool   `json:"tls,optional"`
}

// Jwt is <prefix>/jwt: the secret that signs and checks back-office admin tokens.
// It is optional so the service can start without it, but then back-office routes refuse
// every request (fail closed) and nobody can log in.
type Jwt struct {
	Secret      string `json:"secret"`
	ExpireHours int    `json:"expire_hours,optional"` // token lifetime; 0 = 3600, the legacy value
}

// Cache is <prefix>/cache. Zero values mean "use the code's default".
type Cache struct {
	UserExpired          int  `json:"user_expired,optional"`
	SessionExpired       int  `json:"session_expired,optional"`
	WalletOrderExpired   int  `json:"wallet_order_expired,optional"`
	WalletBalanceExpired int  `json:"wallet_balance_expired,optional"`
	MaxWalletOrderCount  int  `json:"max_wallet_order_count,optional"`
	BalanceLockTimeout   int  `json:"balance_lock_timeout,optional"`
	VendorCache          bool `json:"vendor_cache,optional"`
	VendorConfigExpired  int  `json:"vendor_config_expired,optional"` // seconds
}

// GrpcService is <prefix>/grpc/server (this gateway's own gRPC listener) and, with the same fields,
// <prefix>/grpc/wallet_service (the address of game-vendor-service).
type GrpcService struct {
	Address          string `json:"address"`
	Timeout          string `json:"timeout,optional"` // duration string, e.g. 5s
	MaxRetries       int    `json:"max_retries,optional"`
	EnableKeepAlive  bool   `json:"enable_keep_alive,optional"`
	KeepAliveTime    string `json:"keep_alive_time,optional"`
	KeepAliveTimeout string `json:"keep_alive_timeout,optional"`
	EnableTLS        bool   `json:"enable_tls,optional"`
	TLSCertFile      string `json:"tls_cert_file,optional"`
	MaxReceiveSize   int    `json:"max_receive_size,optional"`
	MaxSendSize      int    `json:"max_send_size,optional"`
}

// DB is one entry of <prefix>/postgres (a map of connection name -> DB). dsn is a postgres:// URL.
type DB struct {
	Debug           bool   `yaml:"debug"`
	Dsn             string `yaml:"dsn"`
	Remark          string `yaml:"remark"`
	MaxIdleConns    int    `yaml:"max_idle_conns"`
	MaxOpenConns    int    `yaml:"max_open_conns"`
	ConnMaxLifetime int    `yaml:"conn_max_lifetime"`
	ConnMaxIdleTime int    `yaml:"conn_max_idle_time"`
	// Migrate creates or extends the tables at startup. Off by default so production never changes by surprise.
	Migrate bool `yaml:"migrate"`
}

// Connection names inside <prefix>/postgres.
const (
	GameVendorDB = "ns9-game-vendor"
)

// Config holds live (hot-reloading) views of the etcd keys. Call GetConfig on each use.
type Config struct {
	App        configurator.Configurator[App]
	Redis      configurator.Configurator[Redis]
	Redsync    configurator.Configurator[Redsync]
	Jwt        configurator.Configurator[Jwt] // nil when the key is absent
	Cache      configurator.Configurator[Cache]
	GrpcServer configurator.Configurator[GrpcService]
	// WalletService is <prefix>/grpc/wallet_service: where game-vendor-service is, when it is not found
	// through etcd discovery (the legacy gateway always dialed this address). nil when the key is absent.
	WalletService configurator.Configurator[GrpcService]
	// Postgres is read once at startup; ponytail: a changed DSN needs a restart, add a watch if that hurts.
	Postgres map[string]DB
}

// Factory opens a subscription for one full etcd key. Tests pass a fake.
type Factory func(key string) (subscriber.Subscriber, error)

func EtcdFactory(b Bootstrap) Factory {
	return func(key string) (subscriber.Subscriber, error) {
		return subscriber.NewEtcdSubscriber(subscriber.EtcdConf{Hosts: b.Hosts, Key: key, User: b.User, Pass: b.Pass})
	}
}

func watch[T any](f Factory, prefix, name string) (configurator.Configurator[T], error) {
	key := prefix + "/" + name
	sub, err := f(key)
	if err != nil {
		return nil, fmt.Errorf("etcd %s: %w", key, err)
	}
	// YAML is a superset of the JSON some keys use.
	c, err := configurator.NewConfigCenter[T](configurator.Config{Type: "yaml", Log: false}, sub)
	if err != nil {
		return nil, fmt.Errorf("etcd %s: %w", key, err)
	}
	return c, nil
}

// Load opens every key. app, redis, redsync and postgres are required; cache and
// grpc/server fall back to defaults (with a warning) if absent, as the legacy loader allowed.
func Load(b Bootstrap, f Factory) (*Config, error) {
	c := &Config{}
	var err error
	if c.App, err = watch[App](f, b.Key, "app"); err != nil {
		return nil, err
	}
	if c.Redis, err = watch[Redis](f, b.Key, "redis"); err != nil {
		return nil, err
	}
	if c.Redsync, err = watch[Redsync](f, b.Key, "redsync"); err != nil {
		return nil, err
	}
	if c.Jwt, err = watch[Jwt](f, b.Key, "jwt"); err != nil {
		logx.Infof("config: %s/jwt unavailable (%v): back-office routes will refuse all requests", b.Key, err)
		c.Jwt = nil
	}
	if c.Cache, err = watch[Cache](f, b.Key, "cache"); err != nil {
		logx.Infof("config: %s/cache unavailable (%v), using defaults", b.Key, err)
		c.Cache = nil
	}
	if c.GrpcServer, err = watch[GrpcService](f, b.Key, "grpc/server"); err != nil {
		logx.Infof("config: %s/grpc/server unavailable (%v), using defaults", b.Key, err)
		c.GrpcServer = nil
	}

	if c.WalletService, err = watch[GrpcService](f, b.Key, "grpc/wallet_service"); err != nil {
		logx.Infof("config: %s/grpc/wallet_service unavailable (%v): the wallet service is found through etcd discovery", b.Key, err)
		c.WalletService = nil
	}

	if c.Postgres, err = LoadPostgres(b, f); err != nil {
		return nil, err
	}
	return c, nil
}

// LoadPostgres reads only <prefix>/postgres, for tools that need the database and nothing else (cmd/migrate).
func LoadPostgres(b Bootstrap, f Factory) (map[string]DB, error) {
	var dbs map[string]DB
	sub, err := f(b.Key + "/postgres")
	if err != nil {
		return nil, fmt.Errorf("etcd %s/postgres: %w", b.Key, err)
	}
	raw, err := sub.Value()
	if err != nil {
		return nil, fmt.Errorf("etcd %s/postgres: %w", b.Key, err)
	}
	if err := yaml.Unmarshal([]byte(raw), &dbs); err != nil || len(dbs) == 0 {
		return nil, fmt.Errorf("etcd %s/postgres: no usable connections (%v)", b.Key, err)
	}
	for _, name := range []string{GameVendorDB} {
		if dbs[name].Dsn == "" {
			return nil, fmt.Errorf("etcd %s/postgres: connection %q has no dsn", b.Key, name)
		}
	}
	return dbs, nil
}

// PemFetcher reads a raw (non-config) value stored under <prefix>/pem/<name> in etcd, e.g. a vendor's
// signing key. Each call opens a short-lived connection; callers cache what they read.
func (b Bootstrap) PemFetcher() func(ctx context.Context, name string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		cli, err := clientv3.New(b.Etcd())
		if err != nil {
			return "", fmt.Errorf("etcd: %w", err)
		}
		defer cli.Close()
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		key := b.Key + "/pem/" + name
		r, err := cli.Get(ctx, key)
		if err != nil {
			return "", fmt.Errorf("etcd get %s: %w", key, err)
		}
		if len(r.Kvs) == 0 {
			return "", fmt.Errorf("etcd: %s not found", key)
		}
		return string(r.Kvs[0].Value), nil
	}
}
