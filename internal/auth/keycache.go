package auth

import (
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Defaults for the key cache of the pods that read the writer's database.
const (
	// KeyCacheFresh is how long a looked-up key is served without asking the
	// store again.
	KeyCacheFresh = 30 * time.Second
	// KeyCacheStale is how long a key stays usable while the store cannot
	// answer. A key the store says is gone leaves the cache at once.
	KeyCacheStale = 30 * time.Minute

	keyCacheMax      = 4096
	keyCacheLogEvery = 10 * time.Second
)

// CachedKeyLookup serves API keys from memory so a stalled disk does not stop
// ingest (#671). A key looked up in the last KeyCacheFresh is answered without
// the store. A key older than that is answered from memory too and looked up
// again in the background, so the request never waits on a stalled read. A key
// the store has never given is looked up in the request.
//
// A key the store reports as not found leaves the cache at the next refresh, so
// a revoked key stops working within KeyCacheFresh plus one request.
type CachedKeyLookup struct {
	next   KeyLookup
	fresh  time.Duration
	stale  time.Duration
	now    func() time.Time
	logger *slog.Logger

	mu         sync.Mutex
	keys       map[string]cachedKey
	refreshing map[string]bool
	lastLog    time.Time
}

type cachedKey struct {
	rec APIKeyRecord
	at  time.Time
}

// NewCachedKeyLookup wraps next. Touches go straight through.
func NewCachedKeyLookup(next KeyLookup, fresh, stale time.Duration, logger *slog.Logger) *CachedKeyLookup {
	if logger == nil {
		logger = slog.Default()
	}
	return &CachedKeyLookup{
		next: next, fresh: fresh, stale: stale, now: time.Now, logger: logger,
		keys: map[string]cachedKey{}, refreshing: map[string]bool{},
	}
}

// GetAPIKeyByHash implements KeyLookup.
func (c *CachedKeyLookup) GetAPIKeyByHash(keyHash string) (APIKeyRecord, error) {
	c.mu.Lock()
	if e, ok := c.keys[keyHash]; ok {
		age := c.now().Sub(e.at)
		if age < c.fresh {
			c.mu.Unlock()
			return e.rec, nil
		}
		if age < c.stale {
			if !c.refreshing[keyHash] {
				c.refreshing[keyHash] = true
				go c.refresh(keyHash)
			}
			c.mu.Unlock()
			return e.rec, nil
		}
	}
	c.mu.Unlock()

	rec, err := c.fetch(keyHash)
	c.settle(keyHash, rec, err)
	return rec, err
}

// TouchAPIKey implements KeyLookup.
func (c *CachedKeyLookup) TouchAPIKey(id int64) error { return c.next.TouchAPIKey(id) }

func (c *CachedKeyLookup) refresh(keyHash string) {
	rec, err := c.fetch(keyHash)
	c.mu.Lock()
	delete(c.refreshing, keyHash)
	c.mu.Unlock()
	if err != nil && !errors.Is(err, ErrKeyNotFound) {
		c.logStale(err)
	}
	c.settle(keyHash, rec, err)
}

// fetch asks the store.
func (c *CachedKeyLookup) fetch(keyHash string) (APIKeyRecord, error) {
	return c.next.GetAPIKeyByHash(keyHash)
}

// settle records the store's answer: a key is cached, a key the store does not
// have is forgotten, and any other error leaves the cache as it was.
func (c *CachedKeyLookup) settle(keyHash string, rec APIKeyRecord, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case err == nil:
		if _, held := c.keys[keyHash]; !held && len(c.keys) >= keyCacheMax {
			c.evictOne()
		}
		c.keys[keyHash] = cachedKey{rec: rec, at: c.now()}
	case errors.Is(err, ErrKeyNotFound):
		delete(c.keys, keyHash)
	}
}

// evictOne drops the oldest entry. Caller holds the lock.
func (c *CachedKeyLookup) evictOne() {
	var oldest string
	var oldestAt time.Time
	for k, e := range c.keys {
		if oldest == "" || e.at.Before(oldestAt) {
			oldest, oldestAt = k, e.at
		}
	}
	delete(c.keys, oldest)
}

func (c *CachedKeyLookup) logStale(err error) {
	c.mu.Lock()
	due := c.now().Sub(c.lastLog) >= keyCacheLogEvery
	if due {
		c.lastLog = c.now()
	}
	c.mu.Unlock()
	if due {
		c.logger.Info("api key refresh failed, serving the cached key", "error", err)
	}
}
