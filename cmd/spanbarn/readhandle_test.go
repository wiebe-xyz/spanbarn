package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

func requireWired(t *testing.T, read readSide) {
	t.Helper()
	if read.repo == nil || read.query == nil || read.sessions == nil || read.users == nil || read.cache == nil {
		t.Fatalf("read side not wired: %+v", read)
	}
}

// A reader whose database cannot be opened at start needs no restart: the
// handle connects on use, so the same one judges keys once the file can be
// opened. Until then a stored key gets no verdict, which the API answers with
// 503 (#637, #639).
func TestReadHandleRecoversOnceTheDatabaseCanBeOpened(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	cfg := config.Config{Storage: config.StorageConfig{DBPath: filepath.Join(data, "spanbarn.db")}, SQLite: config.SQLiteConfig{ROCacheMB: 2}}
	// A file where the data directory belongs, so that no connection can open.
	if err := os.WriteFile(data, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.DiscardHandler)
	cfg.Tuning.QueryTimeoutSeconds = 5
	read, err := openReadSide(cfg, nil, logger)
	if err != nil {
		t.Fatalf("open read side: %v", err)
	}
	t.Cleanup(read.Close)
	requireWired(t, read)
	authorizer := auth.NewAuthorizer("", read.keys, logger)

	if _, err := authorizer.AuthorizeIdentity("stored-key"); !errors.Is(err, auth.ErrKeyLookupFailed) {
		t.Fatalf("blocked database: err = %v, want a lookup failure", err)
	}

	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := engine.OpenStorage(context.Background(), cfg.Storage.DBPath, engine.StorageOptions{})
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	repo := repository.NewRepository(store.Main.DB)
	project, err := repo.CreateProject("reopen", "Reopen")
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := repo.CreateAPIKey(project.ID, "k", auth.HashKey("stored-key"), "ingest"); err != nil {
		t.Fatalf("create key: %v", err)
	}

	ident, err := authorizer.AuthorizeIdentity("stored-key")
	if err != nil || ident.ProjectID != project.ID {
		t.Fatalf("same handle after the database appeared: ident = %+v, err = %v", ident, err)
	}
}

// Without a database path a pod has no read side, and keys are judged by the
// static key alone.
func TestNoReadSideWithoutADatabasePath(t *testing.T) {
	read, err := openReadSide(config.Config{}, nil, slog.New(slog.DiscardHandler))
	if err != nil || read.repo != nil || read.keys != nil || read.query != nil || read.cache != nil {
		t.Fatalf("read = %+v, err = %v", read, err)
	}
	read.Close()
}
