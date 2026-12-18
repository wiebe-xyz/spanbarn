package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// retryLostConnection asks again once when the pool handed out a connection that
// was already gone, which a stalled disk under the database produces (#671).
func retryLostConnection(get func() (repository.APIKey, error)) (repository.APIKey, error) {
	k, err := get()
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
		return get()
	}
	return k, err
}

type keyLookupAdapter struct {
	repo *repository.Repository
}

func (a *keyLookupAdapter) GetAPIKeyByHash(keyHash string) (auth.APIKeyRecord, error) {
	k, err := retryLostConnection(func() (repository.APIKey, error) { return a.repo.GetAPIKeyByHash(keyHash) })
	if errors.Is(err, sql.ErrNoRows) {
		return auth.APIKeyRecord{}, auth.ErrKeyNotFound
	}
	if err != nil {
		return auth.APIKeyRecord{}, err
	}
	return auth.APIKeyRecord{
		ID:          k.ID,
		ProjectID:   k.ProjectID,
		Scope:       k.Scope,
		Environment: k.Environment,
	}, nil
}

func (a *keyLookupAdapter) TouchAPIKey(id int64) error {
	return a.repo.TouchAPIKey(id)
}

// readOnlyKeyLookupAdapter serves pods that open the database read-only and
// have no write queue to forward touches over. It reuses keyLookupAdapter's
// GetAPIKeyByHash and drops TouchAPIKey.
//
// Dropping the touch used to be the behaviour everywhere read-only, on the
// grounds that last_used_at was inferable from the spans a key produced. Tail
// sampling keeps 1 trace in 1000 by default, so a perfectly healthy key can
// produce no spans and look identical to a dead one — see newReadOnlyKeyLookup,
// which routes touches through the write queue wherever one exists.
type readOnlyKeyLookupAdapter struct {
	keyLookupAdapter
}

func (a *readOnlyKeyLookupAdapter) TouchAPIKey(_ int64) error { return nil }

// queuedKeyLookupAdapter looks keys up in a read-only repository and sends
// last_used_at bumps to the writer over the write queue, so a pod that cannot
// write still records key usage.
type queuedKeyLookupAdapter struct {
	keyLookupAdapter
	toucher interface{ TouchAPIKey(id int64) error }
}

func (a *queuedKeyLookupAdapter) TouchAPIKey(id int64) error { return a.toucher.TouchAPIKey(id) }

// newReadOnlyKeyLookup builds the KeyLookup used by pods that open SQLite
// read-only (reader, ingest).
//
// Without a write queue there is nowhere to send the touch, so it is dropped
// and last_used_at stays NULL — the same behaviour these pods had before, and
// still preferable to failing auth over a diagnostic column.
//
// The lookup is cached (auth.CachedKeyLookup): a stall of the disk under the
// database then costs no request (#671).
func newReadOnlyKeyLookup(roRepo *repository.Repository, writeQueue *queue.RedisQueue, logger *slog.Logger) auth.KeyLookup {
	base := keyLookupAdapter{repo: roRepo}
	var lookup auth.KeyLookup = &readOnlyKeyLookupAdapter{base}
	if writeQueue != nil {
		lookup = &queuedKeyLookupAdapter{
			keyLookupAdapter: base,
			toucher:          queue.NewTouchPublisher(writeQueue, queue.DefaultTouchInterval, logger),
		}
	}
	return auth.NewCachedKeyLookup(lookup, auth.KeyCacheFresh, auth.KeyCacheStale, logger)
}

// touchSource is the queue side of runTouchConsumer: *queue.RedisQueue.
type touchSource interface {
	ConsumeAPIKeyTouches(ctx context.Context) ([]int64, error)
}

// touchSink applies a touch: *repository.Repository.
type touchSink interface {
	TouchAPIKey(id int64) error
}

// runTouchConsumer drains api-key touches published by reader pods and applies
// them. Runs on the writer, which owns the only read-write connection.
//
// Touches are best-effort telemetry about telemetry: a failure is logged and
// the batch moves on rather than retrying, since a stale last_used_at is not
// worth contending for the write connection with actual span ingest. A failed
// consume goes through backoffAfterConsumeError like the other consumers: it
// warns and waits, so a Redis outage is no hot loop of captured errors
// (SPA-90), and a cancelled context ends the loop without a log line.
func runTouchConsumer(ctx context.Context, writeQueue touchSource, repo touchSink, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		ids, err := writeQueue.ConsumeAPIKeyTouches(ctx)
		if err != nil {
			if !backoffAfterConsumeError(ctx, logger, "apikey touch", err) {
				return
			}
			continue
		}
		for _, id := range ids {
			if err := repo.TouchAPIKey(id); err != nil {
				logger.Warn("apikey touch failed", "id", id, "error", err)
			}
		}
	}
}
