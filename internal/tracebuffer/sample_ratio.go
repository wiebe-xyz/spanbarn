package tracebuffer

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// SettingsReader fetches a settings value by key.
// Satisfied by *repository.Repository.
type SettingsReader interface {
	GetSetting(key string) (string, error)
}

// CachedRatioLookup reads sample ratios from the settings table and caches
// them for cacheTTL to avoid hammering the DB on every trace decision. An
// expired value is served as it is while a background read replaces it, so only
// the first read of a key makes its caller wait. At most maxSettingReads reads
// run at once.
//
// Settings keys (all optional):
//
//	ingest.sample_ratio.default                      → global fallback ratio
//	ingest.sample_ratio.project.{projectID}          → per-project ratio
//	ingest.sample_ratio.project.{projectID}.op.{op}  → per-project + per-operation ratio
//
// A ratio of 1 means keep every trace. 1000 means keep 1 in 1000.
// 0 or negative means use the next level's value.
type CachedRatioLookup struct {
	repo     SettingsReader
	cacheTTL time.Duration

	mu      sync.Mutex
	entries map[string]cachedEntry
	reads   chan struct{} // one slot per settings read in flight
}

type cachedEntry struct {
	value      int
	expiresAt  time.Time
	refreshing bool
}

const maxSettingReads = 2

// NewCachedRatioLookup creates a lookup backed by the given settings reader.
func NewCachedRatioLookup(repo SettingsReader, cacheTTL time.Duration) *CachedRatioLookup {
	return &CachedRatioLookup{
		repo:     repo,
		cacheTTL: cacheTTL,
		entries:  make(map[string]cachedEntry),
		reads:    make(chan struct{}, maxSettingReads),
	}
}

// Ratio returns the most specific configured ratio for (projectID, operation),
// falling back through project-level and global defaults.
func (c *CachedRatioLookup) Ratio(_ context.Context, projectID int64, operation string) int {
	// Most specific: per-project + per-operation.
	opKey := fmt.Sprintf("ingest.sample_ratio.project.%d.op.%s", projectID, operation)
	if v := c.get(opKey); v > 0 {
		return v
	}
	// Per-project default.
	projKey := fmt.Sprintf("ingest.sample_ratio.project.%d", projectID)
	if v := c.get(projKey); v > 0 {
		return v
	}
	// Global default.
	if v := c.get("ingest.sample_ratio.default"); v > 0 {
		return v
	}
	return DefaultSampleRatio
}

// SlowThresholdUs returns the slow threshold in microseconds configured for a
// root operation of a project, 0 when none is set. A trace whose root span of
// that operation lasts longer than it is kept whole, whatever the sample ratio.
//
//	ingest.slow_threshold_us.project.{projectID}.op.{op}
func (c *CachedRatioLookup) SlowThresholdUs(_ context.Context, projectID int64, operation string) int64 {
	if operation == "" {
		return 0
	}
	return int64(c.get(SlowThresholdKey(projectID, operation)))
}

// SlowThresholdKey is the settings key of a per-operation slow threshold.
func SlowThresholdKey(projectID int64, operation string) string {
	return fmt.Sprintf("ingest.slow_threshold_us.project.%d.op.%s", projectID, operation)
}

func (c *CachedRatioLookup) get(key string) int {
	c.mu.Lock()
	entry, ok := c.entries[key]
	// A refresh that finds no free slot is left to a later caller.
	if ok && !entry.refreshing && !time.Now().Before(entry.expiresAt) {
		select {
		case c.reads <- struct{}{}:
			entry.refreshing = true
			c.entries[key] = entry
			go c.load(key, entry.value)
		default:
		}
	}
	c.mu.Unlock()

	if ok {
		return entry.value
	}
	c.reads <- struct{}{}
	return c.load(key, 0)
}

// load reads key, caches it and frees the read slot the caller took. A failed
// read keeps last.
func (c *CachedRatioLookup) load(key string, last int) int {
	defer func() { <-c.reads }()

	val := 0
	if s, err := c.repo.GetSetting(key); err != nil {
		val = last
	} else if n, err := strconv.Atoi(s); err == nil {
		val = n
	}

	c.mu.Lock()
	c.entries[key] = cachedEntry{value: val, expiresAt: time.Now().Add(c.cacheTTL)}
	c.mu.Unlock()
	return val
}

// StaticRatioLookup is a fixed ratio used in tests and standalone mode.
type StaticRatioLookup struct{ ratio int }

func NewStaticRatioLookup(ratio int) *StaticRatioLookup                     { return &StaticRatioLookup{ratio: ratio} }
func (s *StaticRatioLookup) Ratio(_ context.Context, _ int64, _ string) int { return s.ratio }
