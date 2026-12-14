package engine

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"unicode"

	"github.com/XSAM/otelsql"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// sqliteSpanName names a span after the statement's first keyword. It splits
// on any whitespace: a query starting "SELECT\n" became "sqlite.select\n\t(select".
func sqliteSpanName(_ context.Context, _ otelsql.Method, query string) string {
	q := strings.TrimSpace(query)
	if i := strings.IndexFunc(q, unicode.IsSpace); i > 0 {
		return "sqlite." + strings.ToLower(q[:i])
	}
	return "sqlite.exec"
}

// suppressTracingKey marks a context as telemetry-storage work.
type suppressTracingKey struct{}

// WithoutSpanTracing marks ctx so no otelsql span is created for queries run
// under it.
//
// Storing telemetry must not itself emit telemetry. Every span the writer
// inserts would otherwise emit its own sqlite.insert span, which must then be
// inserted, emitting another — a feedback loop whose volume grows with writer
// load. In production that recursion made sqlite.insert alone 876k spans (96%
// of SpanBarn's self-telemetry) and helped fill the disk.
//
// This is deliberately scoped to the telemetry write paths: reads and
// user-facing queries stay instrumented, since they cannot feed themselves.
func WithoutSpanTracing(ctx context.Context) context.Context {
	return context.WithValue(ctx, suppressTracingKey{}, true)
}

func spanTracingSuppressed(ctx context.Context) bool {
	v, _ := ctx.Value(suppressTracingKey{}).(bool)
	return v
}

var otelOpts = []otelsql.Option{
	otelsql.WithAttributes(semconv.DBSystemSqlite),
	otelsql.WithSpanNameFormatter(sqliteSpanName),
	otelsql.WithSpanOptions(otelsql.SpanOptions{
		// A cancelled statement means its caller stopped: a writer shutting
		// down with a checkpoint in flight, or a client that went away. Marked
		// as an error, every rollout could file a new barn-watch signature (#382).
		// A deadline stays an error, since the database was too slow for it.
		RecordError: func(err error) bool { return !errors.Is(err, context.Canceled) },
		SpanFilter: func(ctx context.Context, method otelsql.Method, query string, _ []driver.NamedValue) bool {
			if c := statementCountsFrom(ctx); c != nil {
				c.count(ctx, method, query)
				return false
			}
			return !spanTracingSuppressed(ctx)
		},
	}),
}
