package limiter

import "time"

// Mode controls behavior when Redis is unavailable/times out.
type Mode string

const (
	ModeFailOpen   Mode = "FAIL_OPEN"
	ModeFailClosed Mode = "FAIL_CLOSED"
)

// Config defines token bucket parameters per key.
type Config struct {
	Capacity   int64         // max tokens (burst)
	RefillRate int64         // tokens per second
	RedisTTL   time.Duration // key TTL in Redis
}

// Decision is the result of a rate limit check.
type Decision struct {
	Allowed         bool
	Limit           int64
	Remaining       int64
	RetryAfter      time.Duration
	FromFallback    bool
	RedisError      bool
	FailModeApplied Mode
}

// Limiter checks limits for a given key.
type Limiter interface {
	Allow(key string) (Decision, error)
}
