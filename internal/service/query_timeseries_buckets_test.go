package service

import (
	"testing"
	"time"
)

// The buckets come out oldest first whatever order the map yields, each with
// its effective count and the aggregates source.
func TestTimeseriesBucketsOrdersOldestFirst(t *testing.T) {
	base := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	byBucket := map[time.Time]*aggStats{}
	for i := 4; i >= 0; i-- {
		byBucket[base.Add(time.Duration(i)*time.Minute)] = &aggStats{effective: int64(10 + i), errorCount: int64(i)}
	}

	got := timeseriesBuckets(byBucket)

	if len(got) != 5 {
		t.Fatalf("%d buckets, want 5", len(got))
	}
	for i, b := range got {
		if want := base.Add(time.Duration(i) * time.Minute); !b.Bucket.Equal(want) {
			t.Errorf("bucket %d at %v, want %v", i, b.Bucket, want)
		}
		if b.Count != int64(10+i) || b.ErrorCount != int64(i) || b.Source != SourceAggregates {
			t.Errorf("bucket %d = %+v, want count %d, errors %d, source %q", i, b, 10+i, i, SourceAggregates)
		}
	}
}
