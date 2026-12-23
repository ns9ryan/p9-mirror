// 本文件负责审计目录及其缓存查询。
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// Classification is the audit directory snapshot stored with an event.
type Classification struct {
	ID             int64           `json:"catalogId,string"`
	ModuleCode     string          `json:"moduleCode,omitempty"`
	MenuCode       string          `json:"menuCode,omitempty"`
	ActionKey      string          `json:"actionKey"`
	ActionName     string          `json:"actionName"`
	DisplayKey     string          `json:"displayKey,omitempty"`
	DisplayRules   json.RawMessage `json:"displayRules,omitempty"`
	IngestRules    json.RawMessage `json:"ingestRules,omitempty"`
	DescriptionKey string          `json:"descriptionKey,omitempty"`
}

type Entry struct {
	Classification
	Source    string
	EventType string
	Enabled   bool
}

type Loader interface {
	Lookup(context.Context, []int64) (map[int64]Entry, error)
}

type ActionRef struct {
	Source    string `json:"source"`
	ActionKey string `json:"action_key"`
}

type ActionLoader interface {
	LookupActions(context.Context, []ActionRef) (map[ActionRef]Entry, error)
}

type cachedEntry struct {
	entry   Entry
	expires time.Time
}

type Cache struct {
	loader  Loader
	ttl     time.Duration
	mu      sync.Mutex
	entries map[int64]cachedEntry
	actions map[ActionRef]cachedEntry
}

// NewCache 为审计目录查询创建带过期时间的缓存。
func NewCache(loader Loader, ttl time.Duration) *Cache {
	return &Cache{loader: loader, ttl: ttl, entries: make(map[int64]cachedEntry), actions: make(map[ActionRef]cachedEntry)}
}

// Lookup 按目录 ID 批量查找审计目录项。
func (c *Cache) Lookup(ctx context.Context, ids []int64) (map[int64]Entry, error) {
	return lookupCached(ctx, &c.mu, c.ttl, c.entries, ids, c.loader.Lookup)
}

// LookupActions 按来源和动作键批量查找审计目录项。
func (c *Cache) LookupActions(ctx context.Context, refs []ActionRef) (map[ActionRef]Entry, error) {
	loader, ok := c.loader.(ActionLoader)
	if !ok {
		return nil, errors.New("catalog action lookup unavailable")
	}
	return lookupCached(ctx, &c.mu, c.ttl, c.actions, refs, loader.LookupActions)
}

// lookupCached 从缓存取已知条目，并将未命中的键交给底层加载器。
func lookupCached[K comparable](ctx context.Context, mu *sync.Mutex, ttl time.Duration, cache map[K]cachedEntry,
	keys []K, load func(context.Context, []K) (map[K]Entry, error)) (map[K]Entry, error) {
	now := time.Now()
	entries := make(map[K]Entry, len(keys))
	pending := make(map[K]bool, len(keys))
	var missing []K
	mu.Lock()
	for _, key := range keys {
		if cached, ok := cache[key]; ok && now.Before(cached.expires) {
			entries[key] = cached.entry
		} else if !pending[key] {
			pending[key] = true
			missing = append(missing, key)
		}
	}
	mu.Unlock()
	if len(missing) == 0 {
		return entries, nil
	}
	loaded, err := load(ctx, missing)
	if err != nil {
		return nil, err
	}

	mu.Lock()
	defer mu.Unlock()
	if len(cache)+len(loaded) > 4096 {
		clear(cache)
	}
	expires := now.Add(ttl)
	for key, entry := range loaded {
		entries[key] = entry
		if !cache[key].expires.After(expires) {
			cache[key] = cachedEntry{entry: entry, expires: expires}
		}
	}
	return entries, nil
}
