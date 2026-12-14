package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/spanhist"
)

func (s *QueryService) ListPrompts(ctx context.Context, projectID int64, from, to time.Time, svcFilter, modelFilter string) ([]PromptSummary, error) {
	_, span := tracer.Start(ctx, "query.list_prompts")
	defer span.End()

	from, to, grain := snapRange(from, to)
	cacheKey := fmt.Sprintf("prompts:%d:%s:%s:%d:%d", projectID, svcFilter, modelFilter, from.Unix(), to.Unix())
	return readCached(ctx, s.cache, cacheKey, grain, func(ctx context.Context) ([]PromptSummary, error) {

		groups, err := s.prompts.QueryPromptGroups(ctx, repository.PromptFilter{
			ProjectID: projectID,
			Service:   svcFilter,
			Model:     modelFilter,
			From:      from,
			To:        to,
		})
		if err != nil {
			return nil, err
		}

		result := summarizePrompts(groups)
		sort.Slice(result, func(i, j int) bool {
			return result[i].TotalCostUSD > result[j].TotalCostUSD
		})
		s.attachWindowLoss(ctx, result, projectID, from, to)

		return result, nil
	})
}

func (s *QueryService) GetPromptDetail(ctx context.Context, projectID int64, from, to time.Time, name, model, svcFilter, status, finishReason string) ([]repository.PromptRecord, error) {
	_, span := tracer.Start(ctx, "query.get_prompt_detail")
	defer span.End()

	return s.prompts.QueryPromptRecords(repository.PromptFilter{
		ProjectID:    projectID,
		Service:      svcFilter,
		Name:         name,
		Model:        model,
		Status:       status,
		FinishReason: finishReason,
		From:         from,
		To:           to,
		Limit:        500,
		MaxBodyBytes: maxPromptDetailBytes,
	})
}

type promptSummaryKey struct{ name, model, service string }

// summarizePrompts folds per-project prompt groups into one summary per name,
// model and service. CallCount sums the stored sample weights, so a trace kept
// by the error or slow rule counts once and only a ratio-sampled trace counts
// for more. Scaling every ok call by the project's ratio read 2 calls per record
// on a 1-in-2 project whose traces were all kept (#471).
func summarizePrompts(groups []repository.PromptGroup) []PromptSummary {
	index := map[promptSummaryKey]int{}
	result := make([]PromptSummary, 0, len(groups))
	var hists []spanhist.Hist
	for _, g := range groups {
		k := promptSummaryKey{g.Name, g.Model, g.Service}
		i, ok := index[k]
		if !ok {
			i = len(result)
			index[k] = i
			result = append(result, PromptSummary{Name: g.Name, Model: g.Model, Service: g.Service})
			hists = append(hists, spanhist.Hist{})
		}
		p := &result[i]
		p.GenAISystem = max(p.GenAISystem, g.GenAISystem)
		p.CallCount += g.WeightedCount
		p.StoredCount += g.Count
		p.ErrorCount += g.ErrorCount
		p.TotalTimeUs += g.TotalTimeUs
		p.InputTokens += g.InputTokens
		p.OutputTokens += g.OutputTokens
		p.TotalCostUSD += g.CostUSD
		hists[i].Merge(g.Hist)
	}
	for i := range result {
		p := &result[i]
		if p.CallCount > 0 {
			p.ErrorRate = float64(p.ErrorCount) / float64(p.CallCount)
		}
		p.P50Us = hists[i].Percentile(50)
		p.P95Us = hists[i].Percentile(95)
		p.P99Us = hists[i].Percentile(99)
	}
	return result
}

// maxPromptDetailBytes bounds the prompt and response text of one prompt
// detail response, which lists up to 500 calls (#641).
const maxPromptDetailBytes = 32 << 20

// PromptSummary holds aggregated metrics for a single prompt operation.
type PromptSummary struct {
	Name        string `json:"name"`
	GenAISystem string `json:"genAiSystem"`
	Model       string `json:"model"`
	Service     string `json:"service"`
	// CallCount is the calls the stored records stand for and StoredCount the
	// records themselves. They differ when sampling dropped calls in the range,
	// so a CallCount above StoredCount is an estimate.
	CallCount   int64 `json:"callCount"`
	StoredCount int64 `json:"storedCount"`
	LatencyStats
	TotalTimeUs  int64   `json:"totalTimeUs"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	TotalCostUSD float64 `json:"totalCostUsd"`
	// WindowLostSpans is the spans of this project the span ledger counts as
	// lost before storage in the range, across all its operations. A lost span
	// leaves no stored record, so CallCount and StoredCount cannot show it.
	// Absent for a read over all projects or when the ledger read failed.
	WindowLostSpans *int64 `json:"windowLostSpans,omitempty"`
}
