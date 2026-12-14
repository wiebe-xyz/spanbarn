package selfmetrics

import "testing"

func TestRollupsCountsPersistedRollups(t *testing.T) {
	r := NewRecorder()
	if got := r.Rollups(); got != 0 {
		t.Fatalf("new recorder rollups = %d, want 0", got)
	}
	r.AddRollups(3)
	r.AddRollups(0)
	r.AddRollups(-2)
	r.AddRollups(4)
	if got := r.Rollups(); got != 7 {
		t.Fatalf("rollups = %d, want 7", got)
	}
}

func TestRollupsOnNilRecorderIsZero(t *testing.T) {
	var r *Recorder
	r.AddRollups(5)
	if got := r.Rollups(); got != 0 {
		t.Fatalf("nil recorder rollups = %d, want 0", got)
	}
}
