# Build stage
FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /ratelimit-gateway ./cmd/server

# Run stage
FROM alpine:3.20
RUN adduser -D -g '' appuser
WORKDIR /app
COPY --from=build /ratelimit-gateway /app/ratelimit-gateway
USER appuser
EXPOSE 8080
ENV ADDR=:8080 \
    REDIS_ADDR=redis:6379 \
    REDIS_PASSWORD="" \
    REDIS_DB=0 \
    RL_CAPACITY=10 \
    RL_REFILL_PER_SEC=5 \
    REDIS_TIMEOUT_MS=50 \
    FAIL_MODE=FAIL_OPEN
ENTRYPOINT ["/app/ratelimit-gateway"]
