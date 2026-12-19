package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"example.com/dist-rate-limiter-gateway/internal/metrics"

	"github.com/redis/go-redis/v9"
)

type API struct {
	Metrics *metrics.Metrics
	Redis   *redis.Client
}

func New(metrics *metrics.Metrics, rdb *redis.Client) *API {
	return &API{Metrics: metrics, Redis: rdb}
}

func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("GET /metrics", a.metrics)
	mux.HandleFunc("GET /api/v1/resource", a.resource)
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	redisStatus := "disconnected"
	if a.Redis != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 800*time.Millisecond)
		defer cancel()
		if err := a.Redis.Ping(ctx).Err(); err == nil {
			redisStatus = "connected"
		} else {
			redisStatus = "error"
			status = "degraded"
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": status,
		"redis":  redisStatus,
	})
}

func (a *API) metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(a.Metrics.Render()))
}

func (a *API) resource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"message": "ok",
		"data":    "sample resource",
	})
}
