package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// otlpServingModes are the run modes that accept OTLP spans. Each must route
// them through the TraceBuffer, which is where ratio sampling happens.
// runWriterMode is absent deliberately: it passes a nil ingest handler and
// serves no OTLP.
var otlpServingModes = []string{"runStandalone", "runReaderMode", "runIngestMode"}

// modeStructs names the type whose methods carry a run mode's startup steps,
// for the modes that split runX into steps. The wiring checks read the run
// function and those methods together.
var modeStructs = map[string]string{
	"runStandalone": "standaloneMode",
	"runWriterMode": "writerMode",
}

// TestEveryOTLPModeWiresTheSampler pins the wiring that nothing else checks.
//
// Sampling lives in tracebuffer.TraceBuffer, and a mode opts into it by passing
// api.WithTraceBuffer. A mode that forgets still compiles, still serves, still
// passes every other test — it just silently ingests everything unsampled and
// ignores every ingest.sample_ratio.* setting. runStandalone shipped that way
// and runIngestMode never had it at all; nobody noticed until production's disk
// filled with SpanBarn's own telemetry.
//
// This asserts on source structure rather than behaviour because the run*
// functions build their dependencies inline and then block on Serve, so there is
// no seam to construct one from a test. If you refactor the wiring (e.g. behind
// a shared helper), update samplerWiringCall below — do not delete the test.
func TestEveryOTLPModeWiresTheSampler(t *testing.T) {
	files := parsePackage(t)

	const samplerWiringCall = "WithTraceBuffer"

	for _, mode := range otlpServingModes {
		fn := findMode(files, mode)
		if len(fn) == 0 {
			t.Fatalf("run mode %s not found in package main — if it was renamed or removed, update otlpServingModes", mode)
		}
		if !bodyCalls(fn, samplerWiringCall) {
			t.Errorf("%s serves OTLP but never calls api.%s — spans will be ingested unsampled "+
				"and every ingest.sample_ratio.* setting will be silently ignored", mode, samplerWiringCall)
		}
	}
}

// TestWriterModeServesNoOTLP guards the assumption that lets us exclude the
// writer from the sampling requirement above: it passes a nil ingest handler, so
// there is nothing to sample. If that changes, the writer needs a buffer too.
func TestWriterModeServesNoOTLP(t *testing.T) {
	files := parsePackage(t)

	fn := findMode(files, "runWriterMode")
	if len(fn) == 0 {
		t.Skip("runWriterMode not found")
	}
	if bodyCalls(fn, "NewTraceBuffer") || bodyCalls(fn, "newTraceBuffer") {
		t.Skip("runWriterMode now builds a trace buffer; it presumably serves OTLP — nothing to guard")
	}

	// It must still pass a nil ingest handler to the server constructor.
	var passesNilIngest bool
	for _, decl := range fn {
		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !calleeName(call, "NewServerWithQuery") {
				return true
			}
			// signature: NewServerWithQuery(cfg, ingestHandler, querySvc, sessions, logger, opts...)
			if len(call.Args) >= 2 {
				if id, ok := call.Args[1].(*ast.Ident); ok && id.Name == "nil" {
					passesNilIngest = true
				}
			}
			return true
		})
	}
	if !passesNilIngest {
		t.Error("runWriterMode now passes a non-nil ingest handler: it accepts spans, so it must " +
			"also wire api.WithTraceBuffer — add it to otlpServingModes")
	}
}

// parsePackage parses every non-test source file of package main, since the
// run modes live in separate files.
func parsePackage(t *testing.T) []*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files = append(files, f)
	}
	return files
}

// findMode returns the run function of a mode plus, for a mode that split its
// startup into steps, every method of its mode struct. It returns nil when the
// run function does not exist.
func findMode(files []*ast.File, name string) []*ast.FuncDecl {
	var decls []*ast.FuncDecl
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if fn.Recv == nil && fn.Name.Name == name {
				decls = append(decls, fn)
			}
		}
	}
	if len(decls) == 0 {
		return nil
	}
	if typeName, ok := modeStructs[name]; ok {
		for _, file := range files {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && receiverType(fn) == typeName {
					decls = append(decls, fn)
				}
			}
		}
	}
	return decls
}

// receiverType is the bare type name of a method's receiver, or "".
func receiverType(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	t := fn.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// bodyCalls reports whether any of the declarations contains a call whose
// callee name matches.
func bodyCalls(decls []*ast.FuncDecl, name string) bool {
	found := false
	for _, fn := range decls {
		ast.Inspect(fn, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && calleeName(call, name) {
				found = true
				return false
			}
			return true
		})
	}
	return found
}

// calleeName matches both `name(...)` and `pkg.name(...)`.
func calleeName(call *ast.CallExpr, name string) bool {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name == name
	case *ast.SelectorExpr:
		return fn.Sel.Name == name
	}
	return strings.HasSuffix(exprString(call.Fun), "."+name)
}

func exprString(e ast.Expr) string {
	if sel, ok := e.(*ast.SelectorExpr); ok {
		return sel.Sel.Name
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
