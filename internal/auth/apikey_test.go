package auth

import (
	"encoding/hex"
	"errors"
	"sync/atomic"
	"testing"
)

// mockKeyLookup implements KeyLookup for testing.
type mockKeyLookup struct {
	keys    map[string]APIKeyRecord // keyed by hash
	touched atomic.Int64
}

func newMockKeyLookup() *mockKeyLookup {
	return &mockKeyLookup{keys: make(map[string]APIKeyRecord)}
}

func (m *mockKeyLookup) GetAPIKeyByHash(hash string) (APIKeyRecord, error) {
	if rec, ok := m.keys[hash]; ok {
		return rec, nil
	}
	return APIKeyRecord{}, ErrKeyNotFound
}

func (m *mockKeyLookup) TouchAPIKey(id int64) error {
	m.touched.Add(1)
	return nil
}

func TestAuthorizeStaticKey(t *testing.T) {
	rawKey := "my-secret-api-key"
	hash := HashKey(rawKey)

	a := NewAuthorizer(hash, nil, nil)
	pid, scope, err := a.Authorize(rawKey)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pid != 0 {
		t.Errorf("expected projectID 0, got %d", pid)
	}
	if scope != "full" {
		t.Errorf("expected scope 'full', got %q", scope)
	}
}

func TestAuthorizeWrongKey(t *testing.T) {
	hash := HashKey("correct-key")
	a := NewAuthorizer(hash, nil, nil)

	_, _, err := a.Authorize("wrong-key")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestAuthorizeDBKey(t *testing.T) {
	rawKey := "db-stored-key"
	keyHash := HashKey(rawKey)

	repo := newMockKeyLookup()
	repo.keys[keyHash] = APIKeyRecord{ID: 42, ProjectID: 7, Scope: "ingest"}

	a := NewAuthorizer("", repo, nil) // no static key
	pid, scope, err := a.Authorize(rawKey)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pid != 7 {
		t.Errorf("expected projectID 7, got %d", pid)
	}
	if scope != "ingest" {
		t.Errorf("expected scope 'ingest', got %q", scope)
	}
}

func TestAuthorizeTouchesLastUsed(t *testing.T) {
	rawKey := "touch-test-key"
	keyHash := HashKey(rawKey)

	repo := newMockKeyLookup()
	repo.keys[keyHash] = APIKeyRecord{ID: 1, ProjectID: 1, Scope: "ingest"}

	a := NewAuthorizer("", repo, nil)
	_, _, err := a.Authorize(rawKey)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.touched.Load() != 1 {
		t.Errorf("expected TouchAPIKey called once, got %d", repo.touched.Load())
	}
}

func TestAuthorizeEmptyKey(t *testing.T) {
	a := NewAuthorizer(HashKey("key"), nil, nil)
	_, _, err := a.Authorize("")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for empty key, got %v", err)
	}
}

// The static key is compared with subtle.ConstantTimeCompare on the SHA-256
// of the key. Wall-clock timing of microsecond calls cannot check that on a
// shared CI host (a loaded runner failed a 10x ratio bound), so this test
// checks the outcomes instead, including a key that matches the static key in
// everything but its last byte.
func TestAuthorizeStaticKeyMatchesExactly(t *testing.T) {
	a := NewAuthorizer(HashKey("timing-test-key"), nil, nil)

	if _, scope, err := a.Authorize("timing-test-key"); err != nil || scope != "full" {
		t.Fatalf("valid static key: scope=%q err=%v", scope, err)
	}
	for _, key := range []string{"timing-test-kez", "wrong-key-value!", "timing-test-key-longer"} {
		if _, _, err := a.Authorize(key); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("Authorize(%q) = %v, want ErrUnauthorized", key, err)
		}
	}
}

// NewAPIKey returns 64 hex characters of fresh randomness and the hash
// Authorize looks the key up by.
func TestNewAPIKey(t *testing.T) {
	key, hash, err := NewAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hex.DecodeString(key); err != nil || len(key) != 64 {
		t.Errorf("key %d chars, hex error %v; want 64 hex chars", len(key), err)
	}
	if hash != HashKey(key) {
		t.Error("hash is not HashKey(key)")
	}
	key2, _, err := NewAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if key == key2 {
		t.Error("two keys are identical")
	}
}

// AuthorizeIdentity returns the environment and row id of a database key and
// neither for the static key; Authorize keeps its two-value answer (#558).
func TestAuthorizeIdentityCarriesEnvironment(t *testing.T) {
	repo := newMockKeyLookup()
	repo.keys[HashKey("staging-key")] = APIKeyRecord{ID: 4, ProjectID: 9, Scope: "ingest", Environment: "staging"}
	a := NewAuthorizer(HashKey("static-key"), repo, nil)

	got, err := a.AuthorizeIdentity("staging-key")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Identity{ProjectID: 9, Scope: "ingest", Environment: "staging", KeyID: 4}); got != want {
		t.Errorf("identity = %+v, want %+v", got, want)
	}

	got, err = a.AuthorizeIdentity("static-key")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Identity{Scope: "full"}); got != want {
		t.Errorf("static identity = %+v, want %+v", got, want)
	}

	pid, scope, err := a.Authorize("staging-key")
	if err != nil || pid != 9 || scope != "ingest" {
		t.Errorf("Authorize = %d, %q, %v", pid, scope, err)
	}
	if _, err := a.AuthorizeIdentity("nope"); err == nil {
		t.Error("unknown key authorised")
	}
}

type failingLookup struct{ mockKeyLookup }

func (*failingLookup) GetAPIKeyByHash(string) (APIKeyRecord, error) {
	return APIKeyRecord{}, errors.New("database is locked")
}

func TestAuthorizeLookupFailureIsNotAVerdictOnTheKey(t *testing.T) {
	a := NewAuthorizer("", &failingLookup{}, nil)
	_, _, err := a.Authorize("any-key")
	if !errors.Is(err, ErrKeyLookupFailed) {
		t.Fatalf("expected ErrKeyLookupFailed, got %v", err)
	}
	if errors.Is(err, ErrUnauthorized) {
		t.Fatal("a store failure must not read as an unknown key")
	}
}
