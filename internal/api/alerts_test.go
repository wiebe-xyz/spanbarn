package api

import "testing"

func TestValidateForMinutes(t *testing.T) {
	for n, ok := range map[int]bool{-1: false, 0: true, 5: true, 1440: true, 1441: false} {
		if got := validateForMinutes(n) == ""; got != ok {
			t.Errorf("validateForMinutes(%d) valid = %v, want %v", n, got, ok)
		}
	}
}
