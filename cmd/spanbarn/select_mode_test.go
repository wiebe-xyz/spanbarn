package main

import (
	"strings"
	"testing"
)

func TestSelectModeKnowsEveryMode(t *testing.T) {
	for _, mode := range []string{"standalone", "ingest", "reader", "writer"} {
		start, err := selectMode(mode)
		if err != nil || start == nil {
			t.Errorf("selectMode(%q) = %v, %v; want a start function", mode, start != nil, err)
		}
	}
}

func TestSelectModeRejectsAnUnknownMode(t *testing.T) {
	for _, mode := range []string{"wirter", "Writer", "writer ", "true", "worker", ""} {
		start, err := selectMode(mode)
		if err == nil || start != nil {
			t.Errorf("selectMode(%q) started something; want an error", mode)
			continue
		}
		if !strings.Contains(err.Error(), "SPANBARN_MODE") || !strings.Contains(err.Error(), "standalone, reader, writer or ingest") {
			t.Errorf("selectMode(%q) error %q does not name the variable and the valid modes", mode, err)
		}
	}
}
