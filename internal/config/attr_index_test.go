package config

import (
	"reflect"
	"testing"
)

func TestParseSpanAttrIndex(t *testing.T) {
	got, err := ParseSpanAttrIndex(" worktodo=visit_id , stufftodo=visit_id|session ")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"worktodo": {"visit_id"}, "stufftodo": {"visit_id", "session"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got, err := ParseSpanAttrIndex(""); err != nil || len(got) != 0 {
		t.Fatalf("empty = %v, %v; want nothing", got, err)
	}
	for _, bad := range []string{"worktodo", "=visit_id", "a=", "a=b|c|d|e", "a=b,a=c"} {
		if _, err := ParseSpanAttrIndex(bad); err == nil {
			t.Errorf("ParseSpanAttrIndex(%q) accepted", bad)
		}
	}
}
