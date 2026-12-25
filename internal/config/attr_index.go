package config

import (
	"fmt"
	"strings"
)

// MaxSpanAttrIndexKeys is the most attribute keys one project may index.
const MaxSpanAttrIndexKeys = 3

// ParseSpanAttrIndex reads SPANBARN_SPAN_ATTR_INDEX: "slug=key|key,slug=key".
// It returns the keys per project slug. Any entry it cannot read is an error,
// so a typo cannot read back as a setting that indexes nothing.
func ParseSpanAttrIndex(raw string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		slug, list, ok := strings.Cut(entry, "=")
		slug = strings.TrimSpace(slug)
		if !ok || slug == "" {
			return nil, fmt.Errorf("span attr index entry %q is not slug=key|key", entry)
		}
		if _, dup := out[slug]; dup {
			return nil, fmt.Errorf("span attr index lists project %q twice", slug)
		}
		var keys []string
		for _, k := range strings.Split(list, "|") {
			if k = strings.TrimSpace(k); k != "" {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return nil, fmt.Errorf("span attr index entry %q has no key", entry)
		}
		if len(keys) > MaxSpanAttrIndexKeys {
			return nil, fmt.Errorf("span attr index project %q lists %d keys, the most is %d", slug, len(keys), MaxSpanAttrIndexKeys)
		}
		out[slug] = keys
	}
	return out, nil
}
