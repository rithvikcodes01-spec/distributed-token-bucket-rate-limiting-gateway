package limiter

import (
	"math"
	"sync"
	"time"
)

type memBucket struct {
	tokens     float64
	lastRefill time.Time
}

type MemoryStore struct {
	mu      sync.Mutex
	buckets map[string]*memBucket
	cfg     Config
	stopCh  chan struct{}
}

func NewMemoryStore(cfg Config) *MemoryStore {
	ms := &MemoryStore{
		buckets: make(map[string]*memBucket),
		cfg:     cfg,
		stopCh:  make(chan struct{}),
	}
	go ms.cleanupLoop()
	return ms
}

func (m *MemoryStore) Stop() {
	close(m.stopCh)
}

func (m *MemoryStore) Allow(key string) Decision {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	b, ok := m.buckets[key]
	if !ok {
		b = &memBucket{
			tokens:     float64(m.cfg.Capacity),
			lastRefill: now,
		}
		m.buckets[key] = b
	}

	// refill
	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * float64(m.cfg.RefillRate)
		if b.tokens > float64(m.cfg.Capacity) {
			b.tokens = float64(m.cfg.Capacity)
		}
		b.lastRefill = now
	}

	remaining := int64(math.Floor(b.tokens))
	if remaining < 0 {
		remaining = 0
	}

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		remAfter := int64(math.Floor(b.tokens))
		if remAfter < 0 {
			remAfter = 0
		}
		return Decision{
			Allowed:      true,
			Limit:        m.cfg.Capacity,
			Remaining:    remAfter,
			RetryAfter:   0,
			FromFallback: true,
		}
	}

	// not enough
	need := 1.0 - b.tokens
	retrySec := 0.0
	if m.cfg.RefillRate > 0 {
		retrySec = need / float64(m.cfg.RefillRate)
	} else {
		retrySec = 60.0
	}
	if retrySec < 0.001 {
		retrySec = 0.001
	}
	retry := time.Duration(math.Ceil(retrySec * float64(time.Second)))
	return Decision{
		Allowed:      false,
		Limit:        m.cfg.Capacity,
		Remaining:    0,
		RetryAfter:   retry,
		FromFallback: true,
	}
}

func (m *MemoryStore) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.mu.Lock()
			cutoff := time.Now().Add(-5 * time.Minute)
			for k, b := range m.buckets {
				if b.lastRefill.Before(cutoff) {
					delete(m.buckets, k)
				}
			}
			m.mu.Unlock()
		case <-m.stopCh:
			return
		}
	}
}
