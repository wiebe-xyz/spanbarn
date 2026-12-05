package repository

import (
	"strings"
	"testing"
)

func TestBodyBudgetOmitsTextAfterItIsSpent(t *testing.T) {
	big := strings.Repeat("x", 100)
	recs := []PromptRecord{
		{PromptBody: big, DurationUs: 1},
		{PromptBody: big, ResponseBody: big, DurationUs: 2},
		{PromptBody: "a", DurationUs: 3},
	}
	omitBodiesPast(recs, 50)
	if recs[0].PromptBody != big {
		t.Error("the first record keeps its text even when it alone exceeds the budget")
	}
	for _, r := range recs[1:] {
		if r.PromptBody != OmittedPromptBody {
			t.Errorf("record %d kept its prompt", r.DurationUs)
		}
	}
	if recs[1].ResponseBody != OmittedPromptBody || recs[2].ResponseBody != "" || recs[1].DurationUs != 2 {
		t.Errorf("only text that was there is replaced, the rest stays: %+v", recs[1:])
	}

	free := []PromptRecord{{PromptBody: big}, {PromptBody: big}}
	omitBodiesPast(free, 0)
	if free[1].PromptBody != big {
		t.Error("no budget must leave the text")
	}
}
