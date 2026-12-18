package auth

import (
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeKeys struct {
	mu    sync.Mutex
	calls int
	err   error
	rec   APIKeyRecord
	block chan struct{}
}

func (f *fakeKeys) GetAPIKeyByHash(string) (APIKeyRecord, error) {
	f.mu.Lock()
	f.calls++
	err, rec, block := f.err, f.rec, f.block
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return rec, err
}

func (f *fakeKeys) TouchAPIKey(int64) error { return nil }

func (f *fakeKeys) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeKeys) set(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func cacheWithClock(next KeyLookup) (*CachedKeyLookup, *time.Time) {
	c := NewCachedKeyLookup(next, 30*time.Second, 30*time.Minute, nil)
	at := time.Unix(1_800_000_000, 0)
	c.now = func() time.Time { return at }
	return c, &at
}

func TestCachedKeyLookupAnswersFreshKeysFromMemory(t *testing.T) {
	f := &fakeKeys{rec: APIKeyRecord{ID: 7, ProjectID: 3}}
	c, at := cacheWithClock(f)
	for range 3 {
		rec, err := c.GetAPIKeyByHash("h")
		if err != nil || rec.ID != 7 {
			t.Fatalf("got %+v, %v", rec, err)
		}
		*at = at.Add(5 * time.Second)
	}
	if f.count() != 1 {
		t.Errorf("store asked %d times, want 1", f.count())
	}
}

// A stalled store must not hold up a key it has already given: the request is
// answered from memory while the refresh waits in the background.
func TestCachedKeyLookupDoesNotWaitOnAStalledRefresh(t *testing.T) {
	f := &fakeKeys{rec: APIKeyRecord{ID: 7}}
	c, at := cacheWithClock(f)
	if _, err := c.GetAPIKeyByHash("h"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.block = make(chan struct{})
	f.mu.Unlock()
	*at = at.Add(time.Minute)

	done := make(chan APIKeyRecord, 1)
	go func() {
		rec, _ := c.GetAPIKeyByHash("h")
		done <- rec
	}()
	select {
	case rec := <-done:
		if rec.ID != 7 {
			t.Errorf("got %+v, want the cached key", rec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request waited on the stalled store")
	}
	close(f.block)
}

func TestCachedKeyLookupKeepsServingWhenTheStoreFails(t *testing.T) {
	f := &fakeKeys{rec: APIKeyRecord{ID: 7}}
	c, at := cacheWithClock(f)
	if _, err := c.GetAPIKeyByHash("h"); err != nil {
		t.Fatal(err)
	}
	f.set(errors.New("disk i/o error"))
	*at = at.Add(time.Minute)
	for range 3 {
		if rec, err := c.GetAPIKeyByHash("h"); err != nil || rec.ID != 7 {
			t.Fatalf("got %+v, %v, want the cached key", rec, err)
		}
		waitForNoRefresh(t, c)
	}
	// Past the stale limit the failure reaches the caller, who answers 503.
	*at = at.Add(time.Hour)
	if _, err := c.GetAPIKeyByHash("h"); err == nil {
		t.Error("a key older than the stale limit was served while the store failed")
	}
}

func TestCachedKeyLookupForgetsAKeyTheStoreNoLongerHas(t *testing.T) {
	f := &fakeKeys{rec: APIKeyRecord{ID: 7}}
	c, at := cacheWithClock(f)
	if _, err := c.GetAPIKeyByHash("h"); err != nil {
		t.Fatal(err)
	}
	f.set(ErrKeyNotFound)
	*at = at.Add(time.Minute)
	if _, err := c.GetAPIKeyByHash("h"); err != nil { // served once while the refresh runs
		t.Fatal(err)
	}
	waitForNoRefresh(t, c)
	if _, err := c.GetAPIKeyByHash("h"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("err = %v, want ErrKeyNotFound after the refresh", err)
	}
}

func TestCachedKeyLookupDoesNotCacheAMissingKey(t *testing.T) {
	f := &fakeKeys{err: ErrKeyNotFound}
	c, _ := cacheWithClock(f)
	for range 2 {
		if _, err := c.GetAPIKeyByHash("h"); !errors.Is(err, ErrKeyNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
	if f.count() != 2 {
		t.Errorf("store asked %d times, want 2 (a new key must work at once)", f.count())
	}
}

func waitForNoRefresh(t *testing.T, c *CachedKeyLookup) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		n := len(c.refreshing)
		c.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("refresh did not finish")
}
