package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// toSpanFilter carries the fields every trace read shares into a repository
// filter. excluded is the merged list (the caller's plus the project's saved
// exclusions), so each read passes the list it already resolved. A read adds
// the fields only it uses on the returned value: SearchTraces adds the
// operation, ordering, orphan, expression and paging fields, and the groups
// read adds the environment.
func (f TraceSearchFilter) toSpanFilter(excluded []string) repository.SpanFilter {
	return repository.SpanFilter{
		ProjectID:         f.ProjectID,
		Service:           f.Service,
		Status:            f.Status,
		MinDuration:       f.MinDurationUs,
		ExcludeOperations: excluded,
		From:              f.From,
		To:                f.To,
	}
}

// cacheKey names a grouped-traces result. It lists the fields toSpanFilter
// carries plus the environment the groups read adds, so a field the read
// filters on and the key leaves out would serve one filter's rows to another.
// excluded is the merged list: two requests that differ only in a project's
// saved exclusions read different rows.
func (f TraceSearchFilter) cacheKey(env string, excluded []string) string {
	sf := f.toSpanFilter(excluded)
	return fmt.Sprintf("tracegroups:%d:%q:%q:%d:%q:%d:%d:%q", sf.ProjectID, sf.Service, sf.Status,
		sf.MinDuration, strings.Join(sf.ExcludeOperations, ","), sf.From.Unix(), sf.To.Unix(), env)
}

// TraceSearchFilter holds parameters for searching traces.
type TraceSearchFilter struct {
	ProjectID         int64
	Service           string
	Operation         string
	Status            string
	MinDurationUs     int64
	MinSpans          int
	RootOnly          bool
	SortErrorsFirst   bool
	ExcludeOperations []string
	// HasRoot keeps only traces with (true) or without (false) a root span.
	HasRoot *bool
	// HasOrphans keeps only traces with at least one orphan span.
	HasOrphans bool
	// Environment selects one environment's spans; production also selects the
	// spans that name none. "" reads every environment. ListTraceGroups fills it
	// from the context's environment scope.
	Environment string
	// Expr keeps traces holding a span that matches the filter model. Needs From.
	Expr *filter.Expr
	// AttrKey and AttrValue find the traces holding that value of an indexed
	// span attribute, oldest first (#779). The key must be on the project's
	// allow-list.
	AttrKey   string
	AttrValue string
	From      time.Time
	To        time.Time
	Limit     int
	Offset    int
}

// ErrAttrNotIndexed is returned when a trace search names an attribute that is
// not on the project's index allow-list. The API maps it to a 400.
var ErrAttrNotIndexed = repository.ErrAttrNotIndexed
