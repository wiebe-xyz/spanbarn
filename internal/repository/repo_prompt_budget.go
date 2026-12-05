package repository

// OmittedPromptBody replaces a prompt, response or template that did not fit in
// the byte budget of the read.
const OmittedPromptBody = "[omitted: too much text in this view, open the trace to read it]"

// bodyBudget keeps the text of the first records of a read, up to max bytes in
// total, and omits it from every record after that. The first record always
// keeps its text. The records themselves all stay, so counts, durations and
// costs computed from them do not change. A max of 0 means no budget.
type bodyBudget struct {
	max, used, seen int
}

func (b *bodyBudget) apply(rec *PromptRecord) {
	if b.max <= 0 {
		return
	}
	b.used += len(rec.PromptBody) + len(rec.ResponseBody) + len(rec.PromptTemplate)
	b.seen++
	if b.used <= b.max || b.seen == 1 {
		return
	}
	for _, text := range []*string{&rec.PromptBody, &rec.ResponseBody, &rec.PromptTemplate} {
		if *text != "" {
			*text = OmittedPromptBody
		}
	}
}

// omitBodiesPast applies one budget to records already in memory, in order.
func omitBodiesPast(recs []PromptRecord, maxBytes int) {
	b := bodyBudget{max: maxBytes}
	for i := range recs {
		b.apply(&recs[i])
	}
}
