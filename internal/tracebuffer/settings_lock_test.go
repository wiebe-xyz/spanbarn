package tracebuffer

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

type settingsFunc func(key string) (string, error)

func (f settingsFunc) GetSetting(key string) (string, error) { return f(key) }

func TestAddNeverReadsSettingsUnderTheBufferLock(t *testing.T) {
	var tb *TraceBuffer
	var reads, locked atomic.Int64
	lookup := NewCachedRatioLookup(settingsFunc(func(string) (string, error) {
		reads.Add(1)
		if !tb.mu.TryLock() {
			locked.Add(1)
			return "", nil
		}
		tb.mu.Unlock()
		return "", nil
	}), time.Hour)
	// A cap of 2 spans makes Add rescue and evict, which looks settings up too.
	tb = NewTraceBufferWithRules(time.Hour, 2, RescueRules{SlowThresholdUs: 500}, lookup, testLogger())
	defer tb.Close(time.Now())

	for i := range 6 {
		id := strconv.Itoa(i)
		tb.Add(model.SpanRecord{ProjectID: int64(i), TraceID: id, SpanID: "c" + id, ParentSpanID: "r" + id, Name: "child"})
		tb.Add(model.SpanRecord{ProjectID: int64(i), TraceID: id, SpanID: "r" + id, Name: "GET /" + id, DurationUs: 1000})
	}

	if reads.Load() == 0 {
		t.Fatal("no settings were read")
	}
	if n := locked.Load(); n != 0 {
		t.Fatalf("%d of %d settings reads ran under the buffer lock", n, reads.Load())
	}
}

func TestExpiredSettingIsServedWhileItIsReadAgain(t *testing.T) {
	var reads atomic.Int64
	release := make(chan struct{})
	lookup := NewCachedRatioLookup(settingsFunc(func(string) (string, error) {
		n := reads.Add(1)
		if n == 1 {
			return "5", nil
		}
		<-release
		return "7", nil
	}), 0) // every value is expired as soon as it is cached

	if got := lookup.get("k"); got != 5 {
		t.Fatalf("first read = %d, want 5", got)
	}
	// The second read is blocked until release, so these calls answer only if
	// they do not wait for it.
	for range 3 {
		if got := lookup.get("k"); got != 5 {
			t.Fatalf("while the refresh runs = %d, want 5", got)
		}
	}
	close(release)

	deadline := time.After(5 * time.Second)
	for lookup.get("k") != 7 {
		select {
		case <-deadline:
			t.Fatal("the refreshed value never arrived")
		case <-time.After(time.Millisecond):
		}
	}
}
