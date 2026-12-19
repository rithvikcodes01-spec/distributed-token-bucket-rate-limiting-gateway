package middleware

import (
	"encoding/json"
	"math"
	"net"
	"net/http"
	"strings"

	"example.com/dist-rate-limiter-gateway/internal/limiter"
	"example.com/dist-rate-limiter-gateway/internal/metrics"
)

type RateLimitMiddleware struct {
	Limiter *limiter.Manager
	Metrics *metrics.Metrics
}

func NewRateLimitMiddleware(l *limiter.Manager, m *metrics.Metrics) *RateLimitMiddleware {
	return &RateLimitMiddleware{Limiter: l, Metrics: m}
}

func (rl *RateLimitMiddleware) keyFromRequest(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return "api:" + k
	}
	if u := strings.TrimSpace(r.Header.Get("X-User-Id")); u != "" {
		return "user:" + u
	}
	ip := clientIP(r)
	return "ip:" + ip
}

func clientIP(r *http.Request) string {
	// Best effort
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (rl *RateLimitMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := rl.keyFromRequest(r)
		dec, _ := rl.Limiter.Allow(key)

		// Always set limit headers when available
		if dec.Limit > 0 {
			w.Header().Set("X-RateLimit-Limit", itoa(dec.Limit))
		}
		rem := dec.Remaining
		if rem < 0 {
			rem = 0
		}
		w.Header().Set("X-RateLimit-Remaining", itoa(rem))

		if !dec.Allowed {
			rl.Metrics.IncThrottled()
			retrySec := int64(math.Ceil(dec.RetryAfter.Seconds()))
			if retrySec < 1 {
				retrySec = 1
			}
			w.Header().Set("Retry-After", itoa(retrySec))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":       "rate_limited",
				"retry_after": retrySec,
			})
			return
		}

		rl.Metrics.IncAllowed()
		next.ServeHTTP(w, r)
	})
}

func itoa(v int64) string {
	// small helper to avoid strconv import noise in some snippets; use fmt-like simple conversion
	if v == 0 {
		return "0"
	}
	neg := false
	if v < 0 {
		neg = true
		v = -v
	}
	var buf [32]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
