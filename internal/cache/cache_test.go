package cache

import (
	"context"
	"testing"
	"time"
)

type payload struct {
	N    int    `json:"n"`
	Name string `json:"name"`
}

func TestGetSetRoundTrip(t *testing.T) {
	ctx := context.Background()
	c := New(NewMemoryStore(), time.Minute)

	if _, ok := Get[payload](c, ctx, "k"); ok {
		t.Fatal("empty cache returned a hit")
	}
	Set(c, ctx, "k", payload{N: 3, Name: "x"})
	got, ok := Get[payload](c, ctx, "k")
	if !ok || got != (payload{N: 3, Name: "x"}) {
		t.Fatalf("Get = %+v, %v", got, ok)
	}
}

func TestNilCacheIsAMiss(t *testing.T) {
	ctx := context.Background()
	var c *Cache
	Set(c, ctx, "k", 1)
	SetSWR(c, ctx, "k", 1, time.Minute, time.Hour)
	if _, ok := Get[int](c, ctx, "k"); ok {
		t.Fatal("nil cache hit on Get")
	}
	if _, found, fresh := GetStale[int](c, ctx, "k"); found || fresh {
		t.Fatal("nil cache hit on GetStale")
	}
	if _, found, fresh := GetSWR[int](c, ctx, "k"); found || fresh {
		t.Fatal("nil cache hit on GetSWR")
	}
}

func TestSetWithUnmarshalableValueStoresNothing(t *testing.T) {
	ctx := context.Background()
	c := New(NewMemoryStore(), time.Minute)
	Set(c, ctx, "k", make(chan int))
	SetSWR(c, ctx, "s", make(chan int), time.Minute, time.Hour)
	if _, ok := c.store.Get(ctx, "k"); ok {
		t.Fatal("Set stored a value that cannot be encoded")
	}
	if _, ok := c.store.Get(ctx, "s"); ok {
		t.Fatal("SetSWR stored a value that cannot be encoded")
	}
}

func TestGetWithWrongTypeIsAMiss(t *testing.T) {
	ctx := context.Background()
	c := New(NewMemoryStore(), time.Minute)
	Set(c, ctx, "k", "not a struct")
	if _, ok := Get[payload](c, ctx, "k"); ok {
		t.Fatal("a string decoded into a struct")
	}
	if _, found, _ := GetStale[payload](c, ctx, "k"); found {
		t.Fatal("GetStale decoded a string into a struct")
	}
}

func TestGetStaleFreshThenExpired(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	c := New(store, time.Minute)

	if _, found, _ := GetStale[payload](c, ctx, "k"); found {
		t.Fatal("miss reported as found")
	}

	Set(c, ctx, "k", payload{N: 1})
	v, found, fresh := GetStale[payload](c, ctx, "k")
	if !found || !fresh || v.N != 1 {
		t.Fatalf("fresh entry: %+v found=%v fresh=%v", v, found, fresh)
	}

	// An entry past its TTL is still returned, marked stale.
	store.Set(ctx, "old", []byte(`{"n":2}`), -time.Second)
	v, found, fresh = GetStale[payload](c, ctx, "old")
	if !found || fresh || v.N != 2 {
		t.Fatalf("expired entry: %+v found=%v fresh=%v", v, found, fresh)
	}
}

func TestGetStaleWithCorruptEntryIsAMiss(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	c := New(store, time.Minute)
	store.Set(ctx, "fresh", []byte("{broken"), time.Minute)
	store.Set(ctx, "stale", []byte("{broken"), -time.Second)
	for _, key := range []string{"fresh", "stale"} {
		if _, found, _ := GetStale[payload](c, ctx, key); found {
			t.Fatalf("corrupt %s entry reported as found", key)
		}
	}
	if _, ok := Get[payload](c, ctx, "fresh"); ok {
		t.Fatal("Get returned a corrupt entry")
	}
}

func TestSWRFreshAndStaleWindows(t *testing.T) {
	ctx := context.Background()
	c := New(NewMemoryStore(), time.Minute)

	if _, found, _ := GetSWR[payload](c, ctx, "k"); found {
		t.Fatal("miss reported as found")
	}

	SetSWR(c, ctx, "k", payload{N: 5}, time.Hour, 2*time.Hour)
	v, found, fresh := GetSWR[payload](c, ctx, "k")
	if !found || !fresh || v.N != 5 {
		t.Fatalf("inside the fresh window: %+v found=%v fresh=%v", v, found, fresh)
	}

	// A fresh window already over leaves the entry readable but stale.
	SetSWR(c, ctx, "gone", payload{N: 6}, -time.Hour, time.Hour)
	v, found, fresh = GetSWR[payload](c, ctx, "gone")
	if !found || fresh || v.N != 6 {
		t.Fatalf("past the fresh window: %+v found=%v fresh=%v", v, found, fresh)
	}
}

func TestSWRStaleTTLNeverBelowFreshTTL(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	c := New(store, time.Minute)
	SetSWR(c, ctx, "k", payload{N: 1}, time.Hour, time.Second)
	// The store TTL was raised to the fresh TTL, so the entry is still live.
	if _, ok := store.Get(ctx, "k"); !ok {
		t.Fatal("entry evicted before its fresh window ended")
	}
}

func TestGetSWRServesStaleStoreEntry(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	c := New(store, time.Minute)
	// The store has evicted the entry from Get but GetStale still returns it.
	store.Set(ctx, "k", []byte(`{"f":1,"p":{"n":9}}`), -time.Second)
	v, found, fresh := GetSWR[payload](c, ctx, "k")
	if !found || fresh || v.N != 9 {
		t.Fatalf("%+v found=%v fresh=%v", v, found, fresh)
	}
}

func TestGetSWRCorruptEntries(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	c := New(store, time.Minute)
	store.Set(ctx, "envelope", []byte("{broken"), time.Minute)
	store.Set(ctx, "payload", []byte(`{"f":1,"p":"text"}`), time.Minute)
	for _, key := range []string{"envelope", "payload"} {
		if _, found, _ := GetSWR[payload](c, ctx, key); found {
			t.Fatalf("corrupt %s entry reported as found", key)
		}
	}
}

func TestMemoryStoreExpiry(t *testing.T) {
	ctx := context.Background()
	m := NewMemoryStore()
	m.Set(ctx, "live", []byte("a"), time.Minute)
	m.Set(ctx, "dead", []byte("b"), -time.Second)

	if d, ok := m.Get(ctx, "live"); !ok || string(d) != "a" {
		t.Fatalf("live Get = %q, %v", d, ok)
	}
	if _, ok := m.Get(ctx, "dead"); ok {
		t.Fatal("expired entry returned by Get")
	}
	if d, ok := m.GetStale(ctx, "dead"); !ok || string(d) != "b" {
		t.Fatalf("expired GetStale = %q, %v", d, ok)
	}
	if _, ok := m.GetStale(ctx, "absent"); ok {
		t.Fatal("absent key returned by GetStale")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCloseClosesTheStore(t *testing.T) {
	if err := New(NewMemoryStore(), time.Minute).Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNewRedisStoreRejectsBadURL(t *testing.T) {
	if _, err := NewRedisStore("not a url"); err == nil {
		t.Fatal("a malformed URL was accepted")
	}
}
