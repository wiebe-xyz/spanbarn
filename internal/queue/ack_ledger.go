package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// AckWithLedger removes b from the processing list and queues rows, the span
// ledger counts of b, in one transaction. A writer killed at any point has done
// both or neither, so a batch that replays has counted nothing yet (#646).
// ServerRefused tells whether an error means the rows were not queued.
func (q *RedisQueue) AckWithLedger(ctx context.Context, b *SpanBatch, rows []model.SpanLedgerRow) error {
	if len(rows) == 0 {
		return q.Ack(ctx, b)
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("queue: marshal span-ledger: %w", err)
	}
	_, err = q.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.LPush(ctx, SpanLedgerQueueKey, data)
		p.LRem(ctx, WriteQueueProcessingKey, 1, b.raw)
		return nil
	})
	if err != nil {
		return fmt.Errorf("queue: ack with span ledger: %w", err)
	}
	return nil
}

// ServerRefused reports whether Redis answered a command with an error, as it
// does for a push at its maxmemory. Any other error, such as a lost reply,
// leaves open whether the server ran the command.
func ServerRefused(err error) bool {
	var reply redis.Error
	return errors.As(err, &reply)
}
