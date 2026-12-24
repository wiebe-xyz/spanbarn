package main

import (
	"log/slog"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// applySpanAttrIndex gives repo the allow-list of SPANBARN_SPAN_ATTR_INDEX
// (#779), resolving project slugs to ids. The writer indexes with it and the
// read side refuses a search on any other key. A setting it cannot read, or a
// project it cannot find, is logged at ERROR and indexes nothing for that
// entry: a typo must not read back as a working setting.
func applySpanAttrIndex(repo *repository.Repository, cfg config.Config, logger *slog.Logger) {
	raw := cfg.TraceBuffer.SpanAttrIndex
	if raw == "" {
		return
	}
	bySlug, err := config.ParseSpanAttrIndex(raw)
	if err != nil {
		logger.Error("SPANBARN_SPAN_ATTR_INDEX ignored", "error", err)
		return
	}
	keys := map[int64][]string{}
	for slug, ks := range bySlug {
		p, err := repo.GetProjectBySlug(slug)
		if err != nil {
			logger.Error("span attribute index: project not found", "slug", slug, "error", err)
			continue
		}
		keys[p.ID] = ks
	}
	repo.SetSpanAttrIndexKeys(keys)
	logger.Info("span attribute index", "projects", len(keys))
}
