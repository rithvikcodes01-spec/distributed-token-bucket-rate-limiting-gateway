package limiter

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// FallbackCounter is an optional hook to count fallback events.
type FallbackCounter interface {
	IncRedisFallback()
}

type Manager struct {
	cfg            Config
	mode           Mode
	redisTimeout   time.Duration
	redis          *RedisStore
	memory         *MemoryStore
	fallbackMetric FallbackCounter
}

type ManagerOptions struct {
	Config         Config
	Mode           Mode
	RedisTimeout   time.Duration
	RedisClient    *redis.Client
	FallbackMetric FallbackCounter
}

func NewManager(opt ManagerOptions) *Manager {
	m := &Manager{
		cfg:            opt.Config,
		mode:           opt.Mode,
		redisTimeout:   opt.RedisTimeout,
		memory:         NewMemoryStore(opt.Config),
		fallbackMetric: opt.FallbackMetric,
	}
	if opt.RedisClient != nil {
		m.redis = NewRedisStore(opt.RedisClient, opt.Config)
	}
	return m
}

func (m *Manager) Close() {
	if m.memory != nil {
		m.memory.Stop()
	}
}

func (m *Manager) Allow(key string) (Decision, error) {
	// If no redis configured, use fallback directly.
	if m.redis == nil {
		if m.fallbackMetric != nil {
			m.fallbackMetric.IncRedisFallback()
		}
		d := m.memory.Allow(key)
		d.FailModeApplied = m.mode
		return d, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), m.redisTimeout)
	defer cancel()

	d, err := m.redis.Allow(ctx, key)
	if err == nil {
		d.FailModeApplied = m.mode
		return d, nil
	}

	// Redis error/timeout -> fallback
	if m.fallbackMetric != nil {
		m.fallbackMetric.IncRedisFallback()
	}
	fd := m.memory.Allow(key)
	fd.RedisError = true
	fd.FailModeApplied = m.mode

	if m.mode == ModeFailClosed {
		// deny regardless of memory allow? spec: "support configurable FAIL_OPEN vs FAIL_CLOSED"
		// Common behavior: FAIL_CLOSED denies when dependency unavailable.
		if fd.Allowed {
			// override to deny
			retry := fd.RetryAfter
			if retry <= 0 {
				retry = 1 * time.Second
			}
			return Decision{
				Allowed:         false,
				Limit:           fd.Limit,
				Remaining:       0,
				RetryAfter:      retry,
				FromFallback:    true,
				RedisError:      true,
				FailModeApplied: m.mode,
			}, nil
		}
		fd.Allowed = false
		if fd.RetryAfter <= 0 {
			fd.RetryAfter = 1 * time.Second
		}
		return fd, nil
	}

	// FAIL_OPEN: allow based on fallback (already set)
	return fd, nil
}
