package service

import (
	"fmt"
	"strings"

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
