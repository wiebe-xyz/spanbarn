package alert

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

var metricNow = time.Date(2026, 12, 8, 12, 2, 0, 0, time.UTC)

// gaugeAt returns a queue.depth bucket that started age before 12:00.
func gaugeAt(age time.Duration, v float64) repository.MetricRollup {
	return repository.MetricRollup{
		ProjectID: 1, Name: "queue.depth", Type: "gauge", AttrFingerprint: "fp",
		Bucket: metricNow.Truncate(5 * time.Minute).Add(-age), Count: 1, Sum: v, Min: v, Max: v, Last: v,
	}
}

// firedAt runs one evaluation of rule over rows with 5-minute buckets and
// returns the number of notifications.
func firedAt(t *testing.T, rule repository.Alert, now time.Time, rows ...repository.MetricRollup) int {
	t.Helper()
	repo := newMockRepo()
	rule.ID, rule.ProjectID, rule.Type, rule.Enabled = 1, 1, "metric_threshold", true
	rule.MetricName, rule.MetricAgg, rule.LabelFilters = "queue.depth", "avg", "{}"
	rule.WebhookURL = "https://hook"
	repo.alerts = []repository.Alert{rule}
	repo.rollups = rows

	notifier := &mockNotifier{}
	eval := NewEvaluator(repo, notifier, nil, nil)
	eval.SetAggregateInterval(5 * time.Minute)
	eval.now = func() time.Time { return now }
	if err := eval.Evaluate(context.Background(), 1); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return len(notifier.webhooks)
}

func TestMetricThresholdFiresWheneverTheValueIsOver(t *testing.T) {
	const m = time.Minute
	cases := []struct {
		name      string
		threshold float64
		forMin    int
		rows      []repository.MetricRollup
		want      int
	}{
		{"stays high", 100, 0, []repository.MetricRollup{gaugeAt(15*m, 250), gaugeAt(10*m, 250), gaugeAt(5*m, 250)}, 1},
		{"falling but still over", 100, 0, []repository.MetricRollup{gaugeAt(10*m, 900), gaugeAt(5*m, 101)}, 1},
		{"at the threshold", 100, 0, []repository.MetricRollup{gaugeAt(5*m, 100)}, 0},
		{"above zero", 0, 5, []repository.MetricRollup{gaugeAt(5*m, 1)}, 1},
		{"zero is not above zero", 0, 5, []repository.MetricRollup{gaugeAt(5*m, 0)}, 0},
		{"back under", 100, 0, []repository.MetricRollup{gaugeAt(10*m, 250), gaugeAt(5*m, 20)}, 0},
		{"newest bucket too old", 100, 0, []repository.MetricRollup{gaugeAt(20*m, 250)}, 0},
		{"over for 10 minutes", 100, 10, []repository.MetricRollup{gaugeAt(10*m, 250), gaugeAt(5*m, 250)}, 1},
		{"over for only 5 of 10 minutes", 100, 10, []repository.MetricRollup{gaugeAt(10*m, 20), gaugeAt(5*m, 250)}, 0},
		{"one bucket is not 10 minutes", 100, 10, []repository.MetricRollup{gaugeAt(5*m, 250)}, 0},
		{"missing bucket in the stretch", 100, 10, []repository.MetricRollup{gaugeAt(15*m, 250), gaugeAt(5*m, 250)}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := repository.Alert{Threshold: tc.threshold, ForMinutes: tc.forMin, CooldownMinutes: 30}
			if got := firedAt(t, rule, metricNow, tc.rows...); got != tc.want {
				t.Fatalf("notifications = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestMetricThresholdRepeatsAfterTheCooldown(t *testing.T) {
	rule := repository.Alert{Threshold: 100, CooldownMinutes: 30}
	rows := []repository.MetricRollup{gaugeAt(10*time.Minute, 250), gaugeAt(5*time.Minute, 250)}

	rule.LastTriggeredAt = sql.NullTime{Time: metricNow.Add(-29 * time.Minute), Valid: true}
	if got := firedAt(t, rule, metricNow, rows...); got != 0 {
		t.Fatalf("inside the cooldown: notifications = %d, want 0", got)
	}
	rule.LastTriggeredAt.Time = metricNow.Add(-31 * time.Minute)
	if got := firedAt(t, rule, metricNow, rows...); got != 1 {
		t.Fatalf("after the cooldown: notifications = %d, want 1", got)
	}
}

func TestBucketsFor(t *testing.T) {
	cases := []struct {
		forMinutes int
		width      time.Duration
		want       int
	}{
		{0, 5 * time.Minute, 1},
		{5, 5 * time.Minute, 1},
		{6, 5 * time.Minute, 2},
		{10, 5 * time.Minute, 2},
		{5, time.Minute, 5},
	}
	for _, tc := range cases {
		if got := bucketsFor(tc.forMinutes, tc.width); got != tc.want {
			t.Errorf("bucketsFor(%d, %v) = %d, want %d", tc.forMinutes, tc.width, got, tc.want)
		}
	}
}

// gaugeIn is gaugeAt for a series that carries a deployment.environment label.
func gaugeIn(env string, age time.Duration, v float64) repository.MetricRollup {
	r := gaugeAt(age, v)
	r.Attributes = `{"deployment.environment":"` + env + `"}`
	return r
}

// TestMetricThresholdReadsOnlyItsOwnEnvironment is #773: a staging alert fired
// on production data, so each breach mailed once per environment.
func TestMetricThresholdReadsOnlyItsOwnEnvironment(t *testing.T) {
	const m = time.Minute
	breachInProduction := []repository.MetricRollup{gaugeIn("production", 5*m, 250), gaugeIn("staging", 5*m, 0)}
	cases := []struct {
		name string
		env  string
		rows []repository.MetricRollup
		want int
	}{
		{"production alert sees the production breach", "production", breachInProduction, 1},
		{"staging alert ignores a production breach", "staging", breachInProduction, 0},
		{"staging alert fires on its own breach", "staging", []repository.MetricRollup{gaugeIn("staging", 5*m, 250)}, 1},
		{"no environment reads all", "", breachInProduction, 1},
		{"production also reads series without the label", "production", []repository.MetricRollup{gaugeAt(5*m, 250)}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := repository.Alert{Environment: tc.env, Threshold: 100, CooldownMinutes: 30}
			if got := firedAt(t, rule, metricNow, tc.rows...); got != tc.want {
				t.Fatalf("notifications = %d, want %d", got, tc.want)
			}
		})
	}
}
