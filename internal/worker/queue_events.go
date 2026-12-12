package worker

import "sync/atomic"

// Queue event names, the label values of writer_queue_events_total. Each is a
// path that used to leave a warning line and nothing else, so a loss in the
// span ledger could not be tied to it once the pod that logged it was gone.
const (
	EventConsumeFailed   = "consume_failed"
	EventAckFailed       = "ack_failed"
	EventLedgerRefused   = "ledger_refused"
	EventReclaimedBatch  = "reclaimed_batches"
	EventReclaimedSpans  = "reclaimed_spans"
	EventReclaimFailed   = "reclaim_failed"
	queueEventCountSlots = 6
)

// QueueEventNames lists every event QueueEvent answers for, in a fixed order.
var QueueEventNames = []string{
	EventConsumeFailed, EventAckFailed, EventLedgerRefused,
	EventReclaimedBatch, EventReclaimedSpans, EventReclaimFailed,
}

type queueEvents struct {
	n [queueEventCountSlots]atomic.Int64
}

func (e *queueEvents) add(name string, by int64) {
	for i, n := range QueueEventNames {
		if n == name {
			e.n[i].Add(by)
			return
		}
	}
}

// QueueEvent returns how often the named event happened since the writer
// started, 0 for a name it does not know.
func (w *RedisWorker) QueueEvent(name string) int64 {
	for i, n := range QueueEventNames {
		if n == name {
			return w.events.n[i].Load()
		}
	}
	return 0
}
