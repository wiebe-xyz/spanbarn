package repository

import (
	"testing"
	"time"
)

func TestJobSizeFollowsTheLastJobsTime(t *testing.T) {
	var s jobSize
	if got := s.rows(250); got != 250 {
		t.Fatalf("first job = %d rows, want the ceiling 250", got)
	}
	for _, step := range []struct {
		rows int
		took time.Duration
		want int
	}{
		{250, 5 * time.Second, 50},         // five times over the target
		{50, 82 * time.Second, 10},         // never under the floor
		{10, 700 * time.Millisecond, 10},   // near the target: unchanged
		{10, 100 * time.Millisecond, 20},   // fast: doubles
		{200, 100 * time.Millisecond, 250}, // never over the ceiling
	} {
		s.ran(step.rows, step.took, 10, 250)
		if got := s.rows(250); got != step.want {
			t.Errorf("after %d rows in %v: next = %d, want %d", step.rows, step.took, got, step.want)
		}
	}
}
