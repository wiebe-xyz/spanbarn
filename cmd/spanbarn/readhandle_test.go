package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// A reader whose database cannot be opened at start needs no restart: the
// handle connects on use, so the same one judges keys once the file can be
// opened. Until then a stored key gets no verdict, which the API answers with
// 503 (#637, #639).
func TestReadHandleRecoversOnceTheDatabaseCanBeOpened(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	cfg := config.Config{DBPath: filepath.Join(data, "spanbarn.db"), SQLiteROCacheMB: 2}
	// A file where the data directory belongs, so that no connection can open.
	if err := os.WriteFile(data, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	db, err := openReadDB(cfg)
	if err != nil {
		t.Fatalf("open read handle: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	authorizer := auth.NewAuthorizer("", newReadOnlyKeyLookup(repository.NewReadOnlyRepository(db.DB), nil, nil), nil)

	if _, err := authorizer.AuthorizeIdentity("stored-key"); !errors.Is(err, auth.ErrKeyLookupFailed) {
		t.Fatalf("blocked database: err = %v, want a lookup failure", err)
	}

	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := engine.OpenStorage(context.Background(), cfg.DBPath, engine.StorageOptions{})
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
