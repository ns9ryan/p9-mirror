package uploadlimit

import "github.com/redis/go-redis/v9"

// rateScript 使用Redis时钟消除API机器时间差；同时检查后再更新，拒绝时不拖延其他账号。
// 分站使用滚动60秒窗口；账号另有令牌桶限制短时突发，闲置时最多积累burst个令牌。
var rateScript = redis.NewScript(`
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
local account = KEYS[1] .. ':rate'
local operator = KEYS[2] .. ':rate'
local bucket = KEYS[1] .. ':bucket'
local limits = {tonumber(ARGV[1]), tonumber(ARGV[3])}
local wait = 0
for i, key in ipairs({account, operator}) do
    redis.call('ZREMRANGEBYSCORE', key, '-inf', now - 60000)
    if redis.call('ZCARD', key) >= limits[i] then
        local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
        wait = math.max(wait, tonumber(oldest[2]) + 60000 - now)
    end
end
local capacity = tonumber(ARGV[2])
local state = redis.call('HMGET', bucket, 'tokens', 'at')
local tokens = tonumber(state[1]) or capacity
local at = tonumber(state[2]) or now
tokens = math.min(capacity, tokens + math.max(0, now - at) * limits[1] / 60000)
if tokens < 1 then
    wait = math.max(wait, math.ceil((1 - tokens) * 60000 / limits[1]))
end
if wait > 0 then return math.max(1, math.ceil(wait / 1000)) end
redis.call('HSET', bucket, 'tokens', tokens - 1, 'at', now)
redis.call('PEXPIRE', bucket, 120000)
for _, key in ipairs({account, operator}) do
    redis.call('ZADD', key, now, ARGV[4])
    redis.call('PEXPIRE', key, 60000)
end
return 0
`)

// quotaScript 以Redis日期和固定UTC偏移确定自然日；一次Lua同时占用两级额度。
// 预占记录保存原日期键，跨零点失败仍退回原日期，不会误扣新一天的额度。
var quotaScript = redis.NewScript(`
local clock = redis.call('TIME')
local now = tonumber(clock[1])
local offset = tonumber(ARGV[6])
local day = math.floor((now + offset) / 86400)
local reset = (day + 1) * 86400 - offset
local ttl = reset - now
local account = KEYS[1] .. ':day:' .. day
local operator = KEYS[2] .. ':day:' .. day
local size = tonumber(ARGV[1])
local limits = {{tonumber(ARGV[2]), tonumber(ARGV[3])}, {tonumber(ARGV[4]), tonumber(ARGV[5])}}
for i, key in ipairs({account, operator}) do
    local used = redis.call('HMGET', key, 'count', 'bytes')
    if (tonumber(used[1]) or 0) + 1 > limits[i][1] or
       (tonumber(used[2]) or 0) + size > limits[i][2] then
        return math.max(1, ttl)
    end
end
for _, key in ipairs({account, operator}) do
    redis.call('HINCRBY', key, 'count', 1)
    redis.call('HINCRBY', key, 'bytes', size)
    redis.call('EXPIREAT', key, reset + 3600)
end
redis.call('HSET', KEYS[3], 'account', account, 'operator', operator, 'size', size)
redis.call('EXPIREAT', KEYS[3], reset + 3600)
return 0
`)

// releaseScript 先检查并删除预占ID；重复执行、重复失败回调或跨日释放均不会多退。
var releaseScript = redis.NewScript(`
local record = redis.call('HMGET', KEYS[3], 'account', 'operator', 'size')
if not record[1] then return 0 end
redis.call('DEL', KEYS[3])
for _, key in ipairs({record[1], record[2]}) do
    if redis.call('EXISTS', key) == 1 then
        redis.call('HINCRBY', key, 'count', -1)
        redis.call('HINCRBY', key, 'bytes', -tonumber(record[3]))
    end
end
return 0
`)
