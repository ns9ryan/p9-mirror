// Package uploadlimit 执行图片频率和每日额度检查，不负责鉴权、图片解析或存储。
package uploadlimit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/xerr"
	shared "oa.98ent.com/p9/oss/common/config"
)

// Rejection 保留原xerr响应格式，并让HTTP层添加Retry-After秒数。
type Rejection struct {
	Cause      *xerr.Error // 对外状态码及固定提示，不包含Redis内部信息。
	RetryAfter int64       // 下次可尝试的等待秒数，至少1。
}

func (e *Rejection) Error() string { return e.Cause.Error() }
func (e *Rejection) Unwrap() error { return e.Cause }

// Limit 每次请求使用最新额度；客户端由ServiceContext首次使用时建立并复用。
type Limit struct {
	Client    *redis.Client            // 共用Redis连接池，不在启动时Ping。
	Local     *LocalWindow             // 同一OSS实例共用，Redis执行失败时才计数。
	localOnly bool                     // 本次尝试已在本地扣过次数，不再请求Redis预占。
	Config    shared.ImageLimitsConfig // 本次请求的额度快照。
	Account   string                   // 已认证账号标识，不接受表单传入。
	Operator  string                   // 已认证分站标识；总站使用独立platform空间。
}

// keys 同分站键落在同一Redis槽；账号ID与站点联合隔离，不能跨站共用账号额度。
func (l *Limit) keys() []string {
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(l.Operator)))
	account := fmt.Sprintf("%x", sha256.Sum256([]byte(l.Account)))
	base := "oss:image:{" + scope + "}:"
	return []string{base + "account:" + account, base + "operator"}
}

// Attempt 原子检查账号令牌桶、账号滚动60秒和分站滚动60秒，失败尝试也消耗频率。
// Redis明确超限仍返回429，仅执行故障退到本实例的账号窗口。
func (l *Limit) Attempt(ctx context.Context) error {
	if !l.Config.Enabled {
		return nil
	}
	if l.Client == nil || !l.Config.Valid() {
		return unavailable()
	}
	id, err := requestID()
	if err != nil {
		return unavailable()
	}
	wait, err := l.run(ctx, rateScript, l.keys(),
		l.Config.AccountPerMinute, l.Config.AccountBurst, l.Config.OperatorPerMinute, id)
	if err != nil {
		if err := l.fallback(ctx); err != nil {
			return err
		}
		l.localOnly = true // 仅当前请求降级，下次上传仍先检查Redis。
		return nil
	}
	if wait > 0 {
		return reject("upload.tooFrequent", wait)
	}
	return nil
}

// Reserve 在写对象前原子预占账号及分站的张数和字节数，防止并发检查后超额。
// 成功上传保留占用；明确失败调用Release退回。进程意外退出或Redis回退失败时保守保留到当日结束。
func (l *Limit) Reserve(ctx context.Context, size int64) (*Reservation, error) {
	if !l.Config.Enabled || l.localOnly {
		return nil, nil
	}
	if l.Client == nil || !l.Config.Valid() || size <= 0 {
		return nil, unavailable()
	}
	id, err := requestID()
	if err != nil {
		return nil, unavailable()
	}
	keys := l.keys()
	keys = append(keys, keys[1]+":reservation:"+id)
	r := &Reservation{
		client: l.Client, // 失败时使用同一个Redis连接池退回。
		keys:   keys,     // 本次预占独立ID，重复释放不会多退额度。
	}
	wait, err := l.run(ctx, quotaScript, keys, size, l.Config.AccountDailyCount,
		l.Config.AccountDailyMiB<<20, l.Config.OperatorDailyCount,
		l.Config.OperatorDailyMiB<<20, l.Config.DayUTCOffsetMinutes*60)
	if err != nil {
		// 超时可能发生在Redis已预占之后；用同一预占ID退回，不重复扣减其他请求。
		r.Release()
		return nil, l.fallback(ctx) // 频率检查后Redis才故障，也须通过本地限制才允许写对象。
	}
	if wait > 0 {
		return nil, reject("upload.dailyLimit", wait)
	}
	return r, nil
}

// LocalWindow 仅保存最近一分钟的降级尝试，按认证站点、账号隔离，不增加启动任务。
type LocalWindow struct {
	mu        sync.Mutex
	attempts  map[string][]time.Time
	nextSweep time.Time
}

// fallback 配置错误、请求取消或缺少本地计数器时不放行，降级不补记Redis每日额度。
func (l *Limit) fallback(ctx context.Context) error {
	if ctx.Err() != nil || l.Local == nil || l.Account == "" || l.Operator == "" {
		return unavailable()
	}
	maxAttempts := min(int64(5), l.Config.AccountPerMinute, l.Config.AccountBurst, l.Config.OperatorPerMinute)
	return l.Local.allow(l.Operator+":"+l.Account, int(maxAttempts))
}

// allow 同一把锁完成滚动窗口检查和记录，拒绝时按最早可重试时间返回整秒。
func (window *LocalWindow) allow(account string, maximum int) error {
	window.mu.Lock()
	defer window.mu.Unlock()
	now := time.Now() // 只比较本机单调时间，不受时区或校时影响。
	cutoff := now.Add(-time.Minute)
	if window.attempts == nil {
		window.attempts = make(map[string][]time.Time)
	}
	// 只在降级请求到达时清理闲置账号，每分钟最多扫描一次。
	if !now.Before(window.nextSweep) {
		for key, times := range window.attempts {
			if !times[len(times)-1].After(cutoff) {
				delete(window.attempts, key)
			}
		}
		window.nextSweep = now.Add(time.Minute)
	}
	times := window.attempts[account]
	for len(times) > 0 && !times[0].After(cutoff) {
		times = times[1:]
	}
	if len(times) >= maximum {
		wait := times[len(times)-maximum].Sub(cutoff) // 热更新调小额度时等到足够多的旧记录过期。
		return reject("upload.tooFrequent", int64((wait+time.Second-1)/time.Second))
	}
	window.attempts[account] = append(times, now)
	return nil
}

// Reservation 保存一次预占ID；Lua删除ID后再退额度，重复释放不会多退。
type Reservation struct {
	client *redis.Client // 发起预占的连接，不随请求配置变化。
	keys   []string      // 原账号、分站及预占记录的同槽键。
}

// Release 请求已取消也尝试在独立2秒上下文内退回额度，不重试对象上传。
func (r *Reservation) Release() {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := releaseScript.Run(ctx, r.client, r.keys).Err(); err != nil {
		logx.Errorw("图片失败上传额度退回失败，预占保留至当日结束", logx.Field("error", err.Error()))
	}
}

// run 单次计数最多等待2秒，禁用自动重试，避免超时后重复扣减。
func (l *Limit) run(ctx context.Context, script *redis.Script, keys []string, args ...any) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	value, err := script.Run(ctx, l.Client, keys, args...).Int64()
	if err != nil {
		logx.WithContext(ctx).Errorw("图片上传共享计数失败", logx.Field("error", err.Error()))
		return 0, unavailable()
	}
	return value, nil
}

func requestID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", id[:]), nil
}

func reject(message string, wait int64) error {
	return &Rejection{
		Cause:      xerr.Err(http.StatusTooManyRequests, message), // 429表示请求频率或每日额度已满。
		RetryAfter: max(1, wait),                                  // HTTP头使用整数秒。
	}
}

func unavailable() error {
	return xerr.Err(http.StatusServiceUnavailable, "upload.limitUnavailable")
}
