package calcresolve

import (
	"errors"
	"strings"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/calcfield"
	"github.com/wiebe-xyz/spanbarn/internal/filter"
)

func TestResolverExpandsAField(t *testing.T) {
	set := NewSet([]calcfield.Field{{Name: "slow", Expression: "duration_us > 1000"}})
	got, err := Resolver(set)("slow")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || !strings.Contains(got.SQL, "duration_us") {
		t.Fatalf("resolved = %+v", got)
	}
}

func TestResolverBindsAttributeIdentifiers(t *testing.T) {
	// An identifier that is not a column or another field reads an attribute,
	// through a bound path.
	set := NewSet([]calcfield.Field{{Name: "route_set", Expression: "route <> ''"}})
	got, err := Resolver(set)("route_set")
	if err != nil {
		t.Fatal(err)
	}
	// The string literal is bound too, so the attribute path is the first arg.
	if len(got.Args) != 2 || got.Args[0] != `$."route"` || got.Args[1] != "" {
		t.Fatalf("args = %v", got.Args)
	}
	if strings.Contains(got.SQL, "route") {
		t.Fatalf("attribute name leaked into SQL: %s", got.SQL)
	}
}

func TestResolverExpandsFieldsInPlace(t *testing.T) {
	set := NewSet([]calcfield.Field{
		{Name: "slow", Expression: "duration_us > 1000"},
		{Name: "slow_error", Expression: "slow and status_code = 'error'"},
	})
	got, err := Resolver(set)("slow_error")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.SQL, "slow") {
		t.Fatalf("a field reference was left unexpanded: %s", got.SQL)
	}
}

func TestResolverUnknownKeyIsNil(t *testing.T) {
	set := NewSet([]calcfield.Field{{Name: "slow", Expression: "duration_us > 1000"}})
	got, err := Resolver(set)("other")
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v; want nil, nil", got, err)
	}
}

func TestBuiltinKeysAreNeverShadowed(t *testing.T) {
	set := NewSet([]calcfield.Field{{Name: "duration_us", Expression: "1"}})
	got, err := Resolver(set)("duration_us")
	if err != nil || got != nil {
		t.Fatalf("a field named like a column resolved: %+v, %v", got, err)
	}
}

func TestResolverReportsACycleAsInvalid(t *testing.T) {
	set := NewSet([]calcfield.Field{
		{Name: "a", Expression: "b + 1"},
		{Name: "b", Expression: "a + 1"},
	})
	got, err := Resolver(set)("a")
	if !errors.Is(err, filter.ErrInvalid) {
		t.Fatalf("err = %v, want filter.ErrInvalid", err)
	}
	if got != nil {
		t.Fatalf("resolved = %+v alongside an error", got)
	}
	if !strings.Contains(err.Error(), `"a"`) {
		t.Fatalf("error does not name the field: %v", err)
	}
}

func TestResolverReportsAStoredParseErrorAsInvalid(t *testing.T) {
	set := NewSet([]calcfield.Field{
		{Name: "broken", Expression: "1 +"},
		{Name: "fine", Expression: "duration_us > 1"},
	})
	if _, err := Resolver(set)("broken"); !errors.Is(err, filter.ErrInvalid) {
		t.Fatalf("err = %v, want filter.ErrInvalid", err)
	}
	if got, err := Resolver(set)("fine"); err != nil || got == nil {
		t.Fatalf("one broken field took down another: %+v, %v", got, err)
	}
}
