package config

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"
)

// zeroAllowedKeys are the settings where 0 is a value the operator can set,
// usually as an off switch. Every other integer setting reads 0 as unset.
// Moving a key between the two groups is a behaviour change: edit this list in
// the same change.
var zeroAllowedKeys = []string{
	"SPANBARN_DB_BALLAST_MB",
	"SPANBARN_INGEST_REJECT_DISK_PCT",
	"SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS",
	"SPANBARN_READ_BUDGET_SECONDS",
	"SPANBARN_SPAN_LEDGER_RECHECK_MINUTES",
	"SPANBARN_SQLITE_MMAP_MB",
	"SPANBARN_SQLITE_RO_MMAP_MB",
	"SPANBARN_TRACE_BUFFER_MAX_SPANS",
	"SPANBARN_TRACE_BUFFER_MAX_TRACE_SPANS",
	"SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR",
	"SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS",
}

// minIntSettings is a floor on how many integer settings the scan must find.
// A scan that reads nothing would pass every assertion below.
const minIntSettings = 56

type intSetting struct {
	helper string
	key    string
}

// intSettings lists every integer setting load.go reads, with the helper it
// reads it through, so a setting added later is covered without editing a table.
func intSettings(t *testing.T) []intSetting {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "load.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []intSetting
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || (id.Name != "getenvInt" && id.Name != "getenvInt64" && id.Name != "getenvIntAllowZero") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		key, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, intSetting{helper: id.Name, key: key})
		return true
	})
	return out
}

func readInt(helper, key string, fallback int) int {
	switch helper {
	case "getenvInt64":
		return int(getenvInt64(key, int64(fallback)))
	case "getenvIntAllowZero":
		return getenvIntAllowZero(key, fallback)
	}
	return getenvInt(key, fallback)
}

// Every integer setting, set to "0", gives either 0 (the documented off
// switches) or its fallback (everything else, where 0 reads as unset).
func TestEveryIntSettingHandlesZeroAsDocumented(t *testing.T) {
	settings := intSettings(t)
	if len(settings) < minIntSettings {
		t.Fatalf("found %d integer settings in load.go, want at least %d", len(settings), minIntSettings)
	}
	const fallback = 42
	for _, s := range settings {
		zeroOK := slices.Contains(zeroAllowedKeys, s.key)
		if zeroOK != (s.helper == "getenvIntAllowZero") {
			t.Errorf("%s is read by %s; zeroAllowedKeys says zero allowed = %v", s.key, s.helper, zeroOK)
		}
		want := fallback
		if zeroOK {
			want = 0
		}
		t.Setenv(s.key, "0")
		if got := readInt(s.helper, s.key, fallback); got != want {
			t.Errorf("%s=0 gave %d, want %d", s.key, got, want)
		}
		t.Setenv(s.key, "7")
		if got := readInt(s.helper, s.key, fallback); got != 7 {
			t.Errorf("%s=7 gave %d, want 7", s.key, got)
		}
		for _, bad := range []string{"-3", "x", ""} {
			t.Setenv(s.key, bad)
			if got := readInt(s.helper, s.key, fallback); got != fallback {
				t.Errorf("%s=%q gave %d, want the fallback %d", s.key, bad, got, fallback)
			}
		}
	}
	for _, k := range zeroAllowedKeys {
		if !slices.ContainsFunc(settings, func(s intSetting) bool { return s.key == k }) {
			t.Errorf("zeroAllowedKeys names %s, which config.go does not read as an integer", k)
		}
	}
}

func TestGetenvIntMinBounds(t *testing.T) {
	const key = "SPANBARN_TEST_INT_MIN"
	for raw, want := range map[string]int{"": 9, "4": 9, "5": 5, "6": 6, "x": 9, "99999999999999999999": 9} {
		t.Setenv(key, raw)
		if got := getenvIntMin(key, 9, 5); got != want {
			t.Errorf("min 5, %q: got %d, want %d", raw, got, want)
		}
	}
	t.Setenv(key, "5000000000")
	if got := getenvIntMin(key, int64(1), int64(1)); got != 5000000000 {
		t.Errorf("int64 5e9 = %d", got)
	}
}
