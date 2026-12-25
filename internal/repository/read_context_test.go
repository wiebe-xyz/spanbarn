package repository

import (
	"context"
	"testing"
	"time"
)

func TestReadContextCapsALongerDeadline(t *testing.T) {
	r := &Repository{queryTimeout: time.Second}
	long, cancelLong := context.WithTimeout(t.Context(), time.Hour)
	defer cancelLong()
	ctx, cancel := r.readContext(long)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > maxReadHold {
		t.Fatalf("deadline %v (set %v), want within %v", deadline, ok, maxReadHold)
	}

	short, cancelShort := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancelShort()
	ctx, cancel2 := r.readContext(short)
	defer cancel2()
	want, _ := short.Deadline()
	if got, _ := ctx.Deadline(); !got.Equal(want) {
		t.Fatalf("deadline %v, want the caller's %v", got, want)
	}
}
