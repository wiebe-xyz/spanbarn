package service

// LatencyStats is the error count, error rate and latency percentiles that every
// summary reports. It is embedded, so the JSON keys stay flat and the
// fields keep their names on each summary.
type LatencyStats struct {
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
	P50Us      int64   `json:"p50Us"`
	P95Us      int64   `json:"p95Us"`
	P99Us      int64   `json:"p99Us"`
}
