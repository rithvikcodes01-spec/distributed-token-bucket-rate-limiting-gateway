package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"example.com/dist-rate-limiter-gateway/internal/httpapi"
	"example.com/dist-rate-limiter-gateway/internal/limiter"
	"example.com/dist-rate-limiter-gateway/internal/metrics"
	"example.com/dist-rate-limiter-gateway/internal/middleware"

	"github.com/redis/go-redis/v9"
)

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func main() {
	addr := getenv("ADDR", ":8080")
	redisAddr := getenv("REDIS_ADDR", "localhost:6379")
	redisPassword := getenv("REDIS_PASSWORD", "")
	redisDB := int(getenvInt("REDIS_DB", 0))

	capacity := getenvInt("RL_CAPACITY", 10)
	refillRate := getenvInt("RL_REFILL_PER_SEC", 5) // tokens per second
	redisTimeoutMs := getenvInt("REDIS_TIMEOUT_MS", 50)
	failModeStr := getenv("FAIL_MODE", "FAIL_OPEN")

	failMode := limiter.ModeFailOpen
	if failModeStr == "FAIL_CLOSED" {
		failMode = limiter.ModeFailClosed
	}

	cfg := limiter.Config{
		Capacity:   capacity,
		RefillRate: refillRate,
		RedisTTL:   10 * time.Minute,
	}

	m := metrics.New()

	var rdb *redis.Client
	// Try to init redis (optional but preferred)
	rdb = redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: redisPassword,
		DB:       redisDB,
	})
	// quick ping with timeout
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer pingCancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		log.Printf("redis not available at %s (%v); will rely on fallback depending on mode", redisAddr, err)
		// keep client but manager will handle errors/timeouts; still allow fallback
	} else {
		log.Printf("connected to redis at %s", redisAddr)
	}

	lm := limiter.NewManager(limiter.ManagerOptions{
		Config:         cfg,
		Mode:           failMode,
		RedisTimeout:   time.Duration(redisTimeoutMs) * time.Millisecond,
		RedisClient:    rdb,
		FallbackMetric: m,
	})
	defer lm.Close()

	rlMw := middleware.NewRateLimitMiddleware(lm, m)
	api := httpapi.New(m, rdb)

	mux := http.NewServeMux()
	api.RegisterRoutes(mux)

	// Wrap all routes with rate limit middleware
	handler := rlMw.Wrap(mux)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Start server
	go func() {
		log.Printf("listening on %s (capacity=%d refill=%d/s fail_mode=%s redis_timeout=%dms)", addr, capacity, refillRate, failMode, redisTimeoutMs)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	// Graceful shutdown
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("shutdown signal received")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
	_ = rdb.Close()
	log.Println("server stopped")
}
