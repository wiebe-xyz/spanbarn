# Production retention values

**A row in the `settings` table wins over the environment variable, and the
environment variable wins over the code default.** The configmap alone does not
tell you what production keeps. Read the table as well:
`SELECT key, value FROM settings WHERE key LIKE '%retention%'`.

Values read on 2026-12-24:

| Data | Live | Set by | Configmap or default it overrides |
|---|---|---|---|
| Interesting spans (errors, slow, sampled) | 8 h | settings `retention_interesting_hours` | default 48 h |
| Ordinary (boring) spans | 30 min | default | |
| Error samples | 7 days | settings `retention_error_days` | configmap 30, default 90 |
| Aggregates | 7 days | settings `retention_aggregated_days` | configmap 90, default 30 |
| Raw metrics | 1 day | settings `metrics_retention_days` | default 7 |
| 5 minute metric rollups | 2 days | configmap `SPANBARN_METRIC_ROLLUP_RETENTION_DAYS` | |
| Logs | 24 h | settings `log_retention_hours` | configmap 72 |
| Logs, project 88 | 168 h | settings `retention.log_hours.project.88` | |
| Error logs | 30 days | settings `error_log_retention_days` | |
| Error exemplars | 30 days | default | |
| Prompts | 30 days | default | |
| Project 5, at most | 48 h | settings `retention.max_hours.project.5` | |

The disk ladder can shorten these windows: from 75% of the volume used, and
again from 90% (`SPANBARN_RETENTION_DISK_ELEVATED_PCT`, `..._CRITICAL_PCT`;
floors in `internal/retention/windows.go`). At 2026-12-24 08:40Z the volume was
28% used.

## Why interesting spans are kept 8 hours

The repository default is 48 hours. The production row was set to 8 on
2026-08-17 during the disk-full recovery, when the data volume was about 4.8 GB,
together with `metrics_retention_days` = 1. The settings table stores no author
or timestamp, so who typed it is not recorded; the account is from
[#625](https://github.com/wiebe-xyz/spanbarn/issues/625), which asks to raise it
again and was still open on this date.
