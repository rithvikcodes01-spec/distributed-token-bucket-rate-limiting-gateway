package limiter

// tokenBucketLua is an atomic token bucket.
// KEYS[1] = bucket key
// ARGV[1] = now_ms (int)
// ARGV[2] = capacity (int)
// ARGV[3] = refill_rate_per_sec (int)
// ARGV[4] = ttl_seconds (int)
// Returns: {allowed (0/1), remaining (int), retry_after_ms (int), limit (int), tokens_after (int)}
const tokenBucketLua = `
local key = KEYS[1]
local now_ms = tonumber(ARGV[1])
local capacity = tonumber(ARGV[2])
local refill_rate = tonumber(ARGV[3])
local ttl_seconds = tonumber(ARGV[4])

local data = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])

if tokens == nil then
  tokens = capacity
  ts = now_ms
end

local elapsed_ms = now_ms - ts
if elapsed_ms < 0 then
  elapsed_ms = 0
end
local refill = math.floor(elapsed_ms * refill_rate / 1000.0)
if refill > 0 then
  tokens = tokens + refill
  if tokens > capacity then
    tokens = capacity
  end
  ts = now_ms
end

local allowed = 0
local retry_after_ms = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  allowed = 0
  if refill_rate <= 0 then
    retry_after_ms = 60000
  else
    local need = 1 - tokens
    retry_after_ms = math.ceil((need * 1000.0) / refill_rate)
    if retry_after_ms < 1 then
      retry_after_ms = 1
    end
  end
end

redis.call('HMSET', key, 'tokens', tokens, 'ts', ts)
if ttl_seconds > 0 then
  redis.call('EXPIRE', key, ttl_seconds)
end

local remaining = tokens
if remaining < 0 then
  remaining = 0
end

return {allowed, remaining, retry_after_ms, capacity, tokens}
`
