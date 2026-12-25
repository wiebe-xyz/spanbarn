package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// readSide is what a pod without the writer builds on its read-only database.
// Every field is nil when no database path is configured.
type readSide struct {
	db       *engine.DB
	repo     *repository.Repository
	keys     auth.KeyLookup
	query    *service.QueryService
	sessions *session.Service
	users    *auth.UserAuthenticator
	cache    *cache.Cache
}

// openReadSide wires the read-only database. The handle connects on use: a
// database that cannot be opened yet fails the queries, not this call, and they
// recover by themselves. A nil writeQueue records no key use.
func openReadSide(cfg config.Config, writeQueue *queue.RedisQueue, logger *slog.Logger) (readSide, error) {
	if cfg.Storage.DBPath == "" {
		return readSide{}, nil
	}
	db, err := openReadDB(cfg)
	if err != nil {
		return readSide{}, fmt.Errorf("open read-only database: %w", err)
	}
	repo := repository.NewReadOnlyRepository(db.DB)
	applySpanAttrIndex(repo, cfg, logger)
	if cfg.Tuning.QueryTimeoutSeconds > 0 {
		repo.SetQueryTimeout(time.Duration(cfg.Tuning.QueryTimeoutSeconds) * time.Second)
	}
	query := service.NewQueryService(repo, logger, tracebuffer.NewCachedRatioLookup(repo, time.Minute))
	applySpanRollupReads(query, cfg)
	queryCache := newQueryCache(cfg, logger, false)
	query.SetCache(queryCache)
	query.SetWarmHold(walOverFlushPause(repo, cfg.Storage.DBPath))
	return readSide{
		db:       db,
		repo:     repo,
		keys:     newReadOnlyKeyLookup(repo, writeQueue, logger),
		query:    query,
		sessions: newSessionService(repo, cfg, logger),
		users:    auth.NewUserAuthenticator(&userLookupAdapter{repo: repo}, logger),
		cache:    queryCache,
	}, nil
}

// Close closes the cache and the database, if any were opened.
func (s readSide) Close() {
	if s.cache != nil {
		s.cache.Close()
	}
	if s.db != nil {
		s.db.Close()
	}
}
