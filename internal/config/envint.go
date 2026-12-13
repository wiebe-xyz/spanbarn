package config

import (
	"os"
	"strconv"
)

// getenvIntMin reads an integer environment variable that must be at least
// min. An unset, unparsable or smaller value gives fallback. The three wrappers
// below fix min for the settings that share a rule.
func getenvIntMin[T int | int64](key string, fallback, min T) T {
	if raw := os.Getenv(key); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && T(parsed) >= min && int64(T(parsed)) == parsed {
			return T(parsed)
		}
	}
	return fallback
}

// getenvInt reads a setting that must be above zero. It reads "0" as unset and
// returns the fallback, so it cannot carry an off switch: use getenvIntAllowZero
// or getenvBool for those.
func getenvInt(key string, fallback int) int {
	return getenvIntMin(key, fallback, 1)
}

// getenvInt64 is getenvInt for byte sizes.
func getenvInt64(key string, fallback int64) int64 {
	return getenvIntMin(key, fallback, int64(1))
}

// getenvIntAllowZero is getenvInt for settings where 0 is a meaningful value
// (usually "off"). Negative and unparsable values fall back.
func getenvIntAllowZero(key string, fallback int) int {
	return getenvIntMin(key, fallback, 0)
}
