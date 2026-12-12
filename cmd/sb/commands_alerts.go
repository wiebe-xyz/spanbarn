package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"strconv"
)

// alertBody is what POST /api/v1/alerts takes. It mirrors the dashboard form.
type alertBody struct {
	ProjectID        int64             `json:"projectId"`
	Environment      string            `json:"environment,omitempty"`
	Service          string            `json:"service,omitempty"`
	Operation        string            `json:"operation,omitempty"`
	Type             string            `json:"type"`
	Threshold        float64           `json:"threshold"`
	ComparisonWindow int               `json:"comparisonWindow,omitempty"`
	ForMinutes       int               `json:"forMinutes,omitempty"`
	CooldownMinutes  int               `json:"cooldownMinutes,omitempty"`
	WebhookURL       string            `json:"webhookUrl,omitempty"`
	Email            string            `json:"email,omitempty"`
	Enabled          bool              `json:"enabled"`
	MetricName       string            `json:"metricName,omitempty"`
	MetricAgg        string            `json:"metricAgg,omitempty"`
	LabelFilters     map[string]string `json:"labelFilters,omitempty"`
}

// cmdAlerts dispatches `sb alerts list|create|delete`. Changing alerts needs a
// session login or an IamBarn M2M client with the owner role; a read key lists
// nothing here because the alert routes do not take one.
func cmdAlerts(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: sb alerts <list|create|delete> [flags]")
	}
	switch args[0] {
	case "list":
		return cmdAlertsList(args[1:])
	case "create":
		return cmdAlertsCreate(args[1:])
	case "delete":
		return cmdAlertsDelete(args[1:])
	default:
		return fmt.Errorf("unknown alerts subcommand: %s", args[0])
	}
}

// projectScopedID resolves the project the command names to its numeric id and
// refuses when no project is set, because an alert always belongs to one.
func projectScopedID(client *Client) (int64, error) {
	id, err := client.resolveProjectID()
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("a project is required: pass --project SLUG or run 'sb init'")
	}
	return id, nil
}

func cmdAlertsList(args []string) error {
	fs := flag.NewFlagSet("alerts list", flag.ContinueOnError)
	project := commonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := scopedClient(*project)
	if err != nil {
		return err
	}
	id, err := projectScopedID(client)
	if err != nil {
		return err
	}
	data, err := client.get("/api/v1/alerts?project_id=" + strconv.FormatInt(id, 10))
	if err != nil {
		return err
	}
	return emit(data)
}

func cmdAlertsCreate(args []string) error {
	fs := flag.NewFlagSet("alerts create", flag.ContinueOnError)
	project := commonFlags(fs)
	body := alertBody{}
	fs.StringVar(&body.Type, "type", "metric_threshold", "alert type: latency|error_rate|metric_threshold")
	fs.StringVar(&body.MetricName, "metric", "", "metric name (metric_threshold)")
	fs.StringVar(&body.MetricAgg, "agg", "", "metric aggregation: rate|avg|p95|last (default last)")
	fs.Float64Var(&body.Threshold, "threshold", 0, "fires when the value is over this")
	fs.IntVar(&body.ForMinutes, "for", 0, "minutes the value has to stay over the threshold (metric_threshold)")
	fs.IntVar(&body.ComparisonWindow, "window", 0, "comparison window in minutes (default 10)")
	fs.IntVar(&body.CooldownMinutes, "cooldown", 0, "minutes between notifications (default 30)")
	fs.StringVar(&body.Service, "service", "", "service (latency and error_rate)")
	fs.StringVar(&body.Operation, "operation", "", "operation filter")
	fs.StringVar(&body.Environment, "environment", "", "environment filter")
	fs.StringVar(&body.WebhookURL, "webhook", "", "webhook URL to notify")
	fs.StringVar(&body.Email, "email", "", "email address to notify")
	fs.BoolVar(&body.Enabled, "enabled", true, "create the alert enabled (--enabled=false to create it off)")
	var labels labelFlags
	fs.Var(&labels, "label", "series filter key=value (repeatable): a metric alert watches the series that match")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(labels) > 0 {
		body.LabelFilters = labels
	}
	client, err := scopedClient(*project)
	if err != nil {
		return err
	}
	if body.ProjectID, err = projectScopedID(client); err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	data, err := client.send("POST", "/api/v1/alerts", payload)
	if err != nil {
		return err
	}
	return emit(data)
}

// cmdAlertsDelete deletes one alert of the project. The route deletes by id
// alone, so the command first checks that the id belongs to the named project
// and refuses an id of another one.
func cmdAlertsDelete(args []string) error {
	fs := flag.NewFlagSet("alerts delete", flag.ContinueOnError)
	project := commonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: sb alerts delete [--project SLUG] <alert id>")
	}
	alertID, err := strconv.ParseInt(fs.Arg(0), 10, 64)
	if err != nil {
		return fmt.Errorf("invalid alert id %q", fs.Arg(0))
	}
	client, err := scopedClient(*project)
	if err != nil {
		return err
	}
	projectID, err := projectScopedID(client)
	if err != nil {
		return err
	}
	if err := requireAlertInProject(client, projectID, alertID); err != nil {
		return err
	}
	data, err := client.send("DELETE", "/api/v1/alerts/"+url.PathEscape(strconv.FormatInt(alertID, 10)), nil)
	if err != nil {
		return err
	}
	return emit(data)
}

// requireAlertInProject fails unless the project's alert list holds alertID.
func requireAlertInProject(client *Client, projectID, alertID int64) error {
	data, err := client.get("/api/v1/alerts?project_id=" + strconv.FormatInt(projectID, 10))
	if err != nil {
		return err
	}
	var alerts []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(data, &alerts); err != nil {
		return fmt.Errorf("parse alerts: %w", err)
	}
	for _, a := range alerts {
		if a.ID == alertID {
			return nil
		}
	}
	return fmt.Errorf("alert %d is not an alert of project %q", alertID, client.project)
}
