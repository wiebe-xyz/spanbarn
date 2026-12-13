package service

import (
	"testing"
	"time"
)

func TestAggStatsPercentilesAndErrorRate(t *testing.T) {
	var empty aggStats
	if p50, p95, p99 := empty.percentiles(); p50 != 0 || p95 != 0 || p99 != 0 {
		t.Fatalf("empty stats percentiles = %d %d %d, want zeros", p50, p95, p99)
	}
	if empty.errorRate() != 0 {
		t.Fatalf("empty stats error rate = %v, want 0", empty.errorRate())
	}

	st := aggStats{errorCount: 5, effective: 20, aggP50Sum: 400, aggP95Sum: 800, aggP99Sum: 1200, aggCount: 4}
	if p50, p95, p99 := st.percentiles(); p50 != 100 || p95 != 200 || p99 != 300 {
		t.Fatalf("percentiles = %d %d %d, want 100 200 300", p50, p95, p99)
	}
	if got := st.errorRate(); got != 0.25 {
		t.Fatalf("error rate = %v, want 0.25", got)
	}
}

func TestStatsForCreatesOncePerKey(t *testing.T) {
	byName := map[string]*aggStats{}
	first := statsFor(byName, "web")
	first.count = 3
	if statsFor(byName, "web") != first || len(byName) != 1 {
		t.Fatalf("a second lookup of the same string key must return the same entry")
	}

	byBucket := map[time.Time]*aggStats{}
	at := time.Unix(600, 0)
	statsFor(byBucket, at).count++
	statsFor(byBucket, at).count++
	statsFor(byBucket, at.Add(time.Minute)).count++
	if len(byBucket) != 2 || byBucket[at].count != 2 {
		t.Fatalf("time keys: want 2 entries with 2 folds in the first, got %d entries, %d folds", len(byBucket), byBucket[at].count)
	}

	byOp := map[opKey]*aggStats{}
	statsFor(byOp, opKey{"GET /", "/", "server"}).count++
	statsFor(byOp, opKey{"GET /", "/", "client"}).count++
	if len(byOp) != 2 {
		t.Fatalf("operation keys differing in kind must stay apart, got %d entries", len(byOp))
	}
}
