package queue

import (
	"time"

	"github.com/redis/go-redis/v9"
)

// The node under the queue Redis stalls now and then for a few seconds. A call
// gets a 5 s socket timeout, so a stall of that length finishes in one attempt,
// and up to six retries with 0.5 s to 4 s of backoff between them. A command
// that keeps failing makes at least three attempts over 10 s before it returns
// an error; the forwarder then keeps the batch in the spool and tries again.
const (
	dialTimeout     = 5 * time.Second
	ioTimeout       = 5 * time.Second
	maxRetries      = 6
	minRetryBackoff = 500 * time.Millisecond
	maxRetryBackoff = 4 * time.Second
)

// tuneOptions sets the stall-tolerant timeouts and retry policy on opts. A value
// the URL already carries (for example ?max_retries=2) stays.
func tuneOptions(opts *redis.Options) {
	if opts.DialTimeout == 0 {
		opts.DialTimeout = dialTimeout
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = ioTimeout
	}
	if opts.WriteTimeout == 0 {
		opts.WriteTimeout = ioTimeout
	}
	if opts.MaxRetries == 0 {
		opts.MaxRetries = maxRetries
	}
	if opts.MinRetryBackoff == 0 {
		opts.MinRetryBackoff = minRetryBackoff
	}
	if opts.MaxRetryBackoff == 0 {
		opts.MaxRetryBackoff = maxRetryBackoff
	}
}
