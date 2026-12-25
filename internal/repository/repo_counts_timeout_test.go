package repository

import (
	"context"
	"errors"
	"testing"
	"time"
)

// GetDBCounts counts every span, so it ends at the query timeout.
func TestGetDBCountsEndsAtTheQueryTimeout(t *testing.T) {
	repo := setupTestDB(t)
	repo.SetQueryTimeout(time.Nanosecond)
	if _, err := repo.GetDBCounts(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GetDBCounts = %v, want context.DeadlineExceeded", err)
	}
}
