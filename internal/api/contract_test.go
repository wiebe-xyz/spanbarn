package api

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/service"
)

// contractFile lists, per API type, the JSON field names the Go side sends. The
// web test (web/src/api/contract/contract.test.ts) holds the TypeScript type of
// the same name to the same list at type-check time, so a field renamed, added
// or dropped on one side only fails CI on the side that disagrees.
const contractFile = "../../web/src/api/contract/apiTypeFields.ts"

// contractTypes pairs each TypeScript API type with the Go struct of the same
// name. TypeScript types with no Go struct (request parameters, responses built
// inline) are outside the contract.
var contractTypes = map[string]reflect.Type{
	"Alert":                    reflect.TypeOf(repository.Alert{}),
	"AnalyzeResponse":          reflect.TypeOf(service.AnalyzeResponse{}),
	"AnalyzeRow":               reflect.TypeOf(service.AnalyzeRow{}),
	"AnalyzeSeriesResponse":    reflect.TypeOf(service.AnalyzeSeriesResponse{}),
	"AttributeComparison":      reflect.TypeOf(service.AttributeComparison{}),
	"AttributeDifference":      reflect.TypeOf(service.AttributeDifference{}),
	"AttributeDiscovery":       reflect.TypeOf(service.AttributeDiscovery{}),
	"AttributeKey":             reflect.TypeOf(service.AttributeKey{}),
	"AttributeValue":           reflect.TypeOf(service.AttributeValue{}),
	"AttributeValueShare":      reflect.TypeOf(service.AttributeValueShare{}),
	"Board":                    reflect.TypeOf(repository.Board{}),
	"BoardPanel":               reflect.TypeOf(repository.BoardPanel{}),
	"DashboardCounts":          reflect.TypeOf(service.DashboardCounts{}),
	"DashboardHeatmap":         reflect.TypeOf(service.DashboardHeatmap{}),
	"DashboardHeatmapCell":     reflect.TypeOf(service.DashboardHeatmapCell{}),
	"DashboardPercentiles":     reflect.TypeOf(service.DashboardPercentiles{}),
	"DatabaseQuerySpan":        reflect.TypeOf(service.DatabaseQuerySpan{}),
	"DatabaseQuerySummary":     reflect.TypeOf(service.DatabaseQuerySummary{}),
	"DependencySummary":        reflect.TypeOf(service.DependencySummary{}),
	"HealthResponse":           reflect.TypeOf(HealthResponse{}),
	"HeatmapResult":            reflect.TypeOf(service.HeatmapResult{}),
	"LogHistogramBucket":       reflect.TypeOf(repository.LogHistogramBucket{}),
	"OperationSummary":         reflect.TypeOf(service.OperationSummary{}),
	"OrphanSpanGroup":          reflect.TypeOf(service.OrphanSpanGroup{}),
	"PromptRecord":             reflect.TypeOf(repository.PromptRecord{}),
	"PromptSummary":            reflect.TypeOf(service.PromptSummary{}),
	"QueryDefinition":          reflect.TypeOf(service.QueryDefinition{}),
	"Release":                  reflect.TypeOf(repository.Release{}),
	"RootlessTraces":           reflect.TypeOf(service.RootlessTraces{}),
	"SavedQuery":               reflect.TypeOf(repository.SavedQuery{}),
	"ServiceMap":               reflect.TypeOf(service.ServiceMap{}),
	"ServiceMapEdge":           reflect.TypeOf(service.ServiceMapEdge{}),
	"ServiceMapNode":           reflect.TypeOf(service.ServiceMapNode{}),
	"ServiceSummary":           reflect.TypeOf(service.ServiceSummary{}),
	"SingleSpanTraceGroup":     reflect.TypeOf(service.SingleSpanTraceGroup{}),
	"Span":                     reflect.TypeOf(repository.Span{}),
	"SpanNameSummary":          reflect.TypeOf(service.SpanNameSummary{}),
	"TimeseriesBucket":         reflect.TypeOf(service.TimeseriesBucket{}),
	"TraceDetail":              reflect.TypeOf(service.TraceDetail{}),
	"TraceGroupSummary":        reflect.TypeOf(service.TraceGroupSummary{}),
	"TraceSummary":             reflect.TypeOf(service.TraceSummary{}),
	"VersionSummary":           reflect.TypeOf(service.VersionSummary{}),
	"WebVitalSummary":          reflect.TypeOf(service.WebVitalSummary{}),
	"WebVitalTimeseriesBucket": reflect.TypeOf(service.WebVitalTimeseriesBucket{}),
}

// jsonFields returns the sorted JSON field names a struct marshals with: the
// tag name, or the Go name when there is none, skipping "-" and unexported
// fields and inlining untagged embedded structs as encoding/json does.
func jsonFields(t reflect.Type) []string {
	var names []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, hasTag := f.Tag.Lookup("json")
		name, _, _ := strings.Cut(tag, ",")
		switch {
		case tag == "-":
		case f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct:
			names = append(names, jsonFields(f.Type)...)
		case !f.IsExported():
		case hasTag && name != "":
			names = append(names, name)
		default:
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	return names
}

// contractSource renders the field lists as the TypeScript module the web test
// imports, one entry per type in name order.
func contractSource() string {
	names := make([]string, 0, len(contractTypes))
	for name := range contractTypes {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("// Generated by `UPDATE_CONTRACT=1 go test ./internal/api -run 'TestAPITypeContract$'`; do not edit.\n")
	b.WriteString("// The JSON field names each Go API struct sends, per TypeScript type of the same name.\n")
	b.WriteString("export const apiTypeFields = {\n")
	for _, name := range names {
		quoted := make([]string, 0, 16)
		for _, f := range jsonFields(contractTypes[name]) {
			quoted = append(quoted, "'"+f+"'")
		}
		b.WriteString("  " + name + ": [" + strings.Join(quoted, ", ") + "],\n")
	}
	b.WriteString("} as const\n")
	return b.String()
}

// The manifest the web test reads equals what the Go structs marshal. Run
// `UPDATE_CONTRACT=1 go test ./internal/api -run TestAPITypeContract` after an
// intended API change, then fix the TypeScript type the web test names.
func TestAPITypeContract(t *testing.T) {
	want := contractSource()
	if os.Getenv("UPDATE_CONTRACT") != "" {
		if err := os.WriteFile(contractFile, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s is out of date with the Go API structs; regenerate it with UPDATE_CONTRACT=1 and update the TypeScript types the web type check names", contractFile)
	}
}

// Every pair names a struct that sends JSON, so an emptied or renamed type
// cannot leave the contract vacuous.
func TestAPITypeContractCoversStructsThatSendFields(tt *testing.T) {
	const wantPairs = 44
	if len(contractTypes) != wantPairs {
		tt.Errorf("%d pairs, want %d: a type was added or removed without updating the contract", len(contractTypes), wantPairs)
	}
	for name, typ := range contractTypes {
		if len(jsonFields(typ)) == 0 {
			tt.Errorf("%s has no JSON fields", name)
		}
	}
}
