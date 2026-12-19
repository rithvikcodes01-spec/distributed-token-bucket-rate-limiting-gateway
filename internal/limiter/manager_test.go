package limiter

import (
	"sync"
	"testing"
	"time"
)

func TestMemoryFallback_BurstAndRefill(t *testing.T) {
	cfg := Config{
		Capacity:   3,
		RefillRate: 2, // 2 tokens per second
		RedisTTL:   time.Minute,
	}
	ms := NewMemoryStore(cfg)
	defer ms.Stop()

	// Burst: allow 3
	for i := 0; i < 3; i++ {
		d := ms.Allow("k1")
		if !d.Allowed {
			t.Fatalf("expected allowed at %d", i)
		}
	}
	// 4th should be denied
	d := ms.Allow("k1")
	if d.Allowed {
		t.Fatalf("expected denied after burst")
	}
	if d.RetryAfter <= 0 {
		t.Fatalf("expected retryAfter > 0")
	}

	// Wait ~1.1s => ~2 tokens refilled
	time.Sleep(1100 * time.Millisecond)
	d = ms.Allow("k1")
	if !d.Allowed {
		t.Fatalf("expected allowed after refill")
	}
}

func TestManager_FallbackWhenNoRedis(t *testing.T) {
	cfg := Config{
		Capacity:   2,
		RefillRate: 1,
		RedisTTL:   time.Minute,
	}
	m := NewManager(ManagerOptions{
		Config:       cfg,
		Mode:         ModeFailOpen,
		RedisTimeout: 50 * time.Millisecond,
		RedisClient:  nil, // no redis
	})
	defer m.Close()

	d1, _ := m.Allow("a")
	d2, _ := m.Allow("a")
	d3, _ := m.Allow("a")
	if !d1.Allowed || !d2.Allowed {
		t.Fatalf("expected first two allowed")
	}
	if d3.Allowed {
		t.Fatalf("expected third denied")
	}
}

func TestManager_ConcurrentBursts(t *testing.T) {
	cfg := Config{
		Capacity:   50,
		RefillRate: 100,
		RedisTTL:   time.Minute,
	}
	m := NewManager(ManagerOptions{
		Config:       cfg,
		Mode:         ModeFailOpen,
		RedisTimeout: 50 * time.Millisecond,
		RedisClient:  nil,
	})
	defer m.Close()

	var wg sync.WaitGroup
	allowedCount := 0
	mu := sync.Mutex{}
	n := 200
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			d, _ := m.Allow("burstkey")
			if d.Allowed {
				mu.Lock()
				allowedCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	// should not exceed capacity by much (allow small race tolerance not expected; but with mutex in memory store it's exact)
	if allowedCount > int(cfg.Capacity) {
		t.Fatalf("allowedCount=%d exceeds capacity=%d", allowedCount, cfg.Capacity)
	}
	if allowedCount == 0 {
		t.Fatalf("expected some allowed")
	}
}
