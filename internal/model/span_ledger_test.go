package model

import "testing"

func TestSpanLedgerBucket(t *testing.T) {
	const us = 1_000_000
	cases := []struct {
		name    string
		startUs int64
		want    int64
	}{
		{"zero", 0, 0},
		{"inside the first bucket", 299*us + 999_999, 0},
		{"first second of the second bucket", 300 * us, 300},
		{"last microsecond before a boundary", 600*us - 1, 300},
		{"on a boundary", 600 * us, 600},
		{"a real timestamp", 1_765_526_461 * us, 1_765_526_400},
		{"sub-second remainder is dropped", 1_765_526_461*us + 123_456, 1_765_526_400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SpanLedgerBucket(tc.startUs)
			if got != tc.want {
				t.Fatalf("SpanLedgerBucket(%d) = %d, want %d", tc.startUs, got, tc.want)
			}
			if got%SpanLedgerBucketSeconds != 0 {
				t.Fatalf("bucket %d is not on a %d s boundary", got, SpanLedgerBucketSeconds)
			}
		})
	}
}
