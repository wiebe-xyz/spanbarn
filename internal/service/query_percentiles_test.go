package service

import (
	"slices"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/spanhist"
)

// A list built from raw durations (error groups, dependencies, database
// queries) and a list built from a stored histogram (root groups, rollups) must
// give the same percentiles for the same data. Before they shared one
// definition the raw path read rank floor(n*p/100), one above the histogram's
// nearest rank: the p50 of 100 durations was the 51st on one list and the 50th
// on the other.
func TestComputePercentilesMatchesTheHistogramPath(t *testing.T) {
	durations := make([]int64, 100)
	for i := range durations {
		durations[i] = int64(i+1) * 10
	}
	var h spanhist.Hist
	for _, d := range durations {
		h.Observe(d)
	}

	gotP50, gotP95, gotP99 := computePercentiles(durations)
	wantP50, wantP95, wantP99 := histPercentiles(h)
	if gotP50 != wantP50 || gotP95 != wantP95 || gotP99 != wantP99 {
		t.Errorf("computePercentiles = %d/%d/%d, histogram path = %d/%d/%d",
			gotP50, gotP95, gotP99, wantP50, wantP95, wantP99)
	}
	// The 100 durations are 10..1000 us: nearest rank puts p50 near 500 and p99
	// near 990, never at the 51st value (510) or the maximum (1000).
	if gotP50 >= 510 || gotP99 >= 1000 {
		t.Errorf("percentiles %d/%d/%d read one rank high", gotP50, gotP95, gotP99)
	}
}

func TestComputePercentilesEdgeCases(t *testing.T) {
	if a, b, c := computePercentiles(nil); a != 0 || b != 0 || c != 0 {
		t.Errorf("no durations = %d/%d/%d, want zeros", a, b, c)
	}
	if a, b, c := computePercentiles([]int64{4200}); a != 4200 || b != 4200 || c != 4200 {
		t.Errorf("one duration = %d/%d/%d, want 4200 each", a, b, c)
	}
}

func TestComputePercentilesIgnoresOrderAndKeepsTheInput(t *testing.T) {
	in := []int64{900, 100, 500, 300, 700, 200, 800, 400, 600, 1000}
	orig := slices.Clone(in)
	a50, a95, a99 := computePercentiles(in)
	if !slices.Equal(in, orig) {
		t.Errorf("computePercentiles reordered its input: %v", in)
	}
	slices.Sort(in)
	b50, b95, b99 := computePercentiles(in)
	if a50 != b50 || a95 != b95 || a99 != b99 {
		t.Errorf("order changed the result: %d/%d/%d vs %d/%d/%d", a50, a95, a99, b50, b95, b99)
	}
}

// The definition itself, pinned: nearest rank on the durations 1..100 is the
// value of that rank. The old raw-duration path read rank floor(n*p/100) and
// returned 51, 96 and 100 here.
func TestComputePercentilesPinsNearestRank(t *testing.T) {
	durations := make([]int64, 100)
	for i := range durations {
		durations[i] = int64(i + 1)
	}
	p50, p95, p99 := computePercentiles(durations)
	if p50 != 50 || p95 != 95 || p99 != 99 {
		t.Errorf("p50/p95/p99 of 1..100 = %d/%d/%d, want 50/95/99", p50, p95, p99)
	}
}
