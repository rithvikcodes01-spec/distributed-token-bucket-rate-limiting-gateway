package metrics

import (
	"fmt"
	"sync/atomic"
)

type Metrics struct {
	allowed            uint64
	throttled          uint64
	redisFallbackCount uint64
}

func New() *Metrics {
	return &Metrics{}
}

func (m *Metrics) IncAllowed()            { atomic.AddUint64(&m.allowed, 1) }
func (m *Metrics) IncThrottled()          { atomic.AddUint64(&m.throttled, 1) }
func (m *Metrics) IncRedisFallback()      { atomic.AddUint64(&m.redisFallbackCount, 1) }

func (m *Metrics) Snapshot() (allowed, throttled, fallback uint64) {
	return atomic.LoadUint64(&m.allowed), atomic.LoadUint64(&m.throttled), atomic.LoadUint64(&m.redisFallbackCount)
}

func (m *Metrics) Render() string {
	a, t, f := m.Snapshot()
	return fmt.Sprintf("allowed_total %d\nthrottled_total %d\nredis_fallback_total %d\n", a, t, f)
}
