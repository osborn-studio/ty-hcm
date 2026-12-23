package service

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
)

// deduper X-Client-Request-Id Redis SETNX 去重(PRD §5.3)。仅缓存 2xx(回放由调用方在成功后写)。
// Redis 异常 fail-open(可用性 > 重复风险,唯一索引仍兜底)。
type deduper struct {
	rdb *redis.Client
	ttl time.Duration
}

// newDeduper 构造去重器(ttlSecs 通常 600s = 10min)。
func newDeduper(rdb *redis.Client, ttlSecs int) *deduper {
	return &deduper{rdb: rdb, ttl: time.Duration(ttlSecs) * time.Second}
}

// acquire SETNX:key 首次写入返回 true(放行);已存在返回 false(命中重复);Redis 异常 fail-open 返回 true + nil err。
func (d *deduper) acquire(ctx context.Context, key string) (bool, error) {
	ok, err := d.rdb.SetNX(ctx, key, "1", d.ttl).Result()
	if err != nil {
		// fail-open:Redis 异常放行(可用性优先,问题接口无自然唯一键时接受极端重复由运维监控)
		return true, nil
	}
	return ok, nil
}

// rateLimiter 单租户滑动窗口限流(ZSET:member=唯一ID,score=毫秒时间戳)。超阈拒 + Retry-After。
type rateLimiter struct {
	rdb    *redis.Client
	window time.Duration
	max    int
}

// rateLimitSeq 包级原子计数器,保证 ZSET member 全局唯一。
// 关键:applyRateLimit 每次调用都 newRateLimiter,若 seq 为实例字段会在同毫秒并发时碰撞({ms}-0)
// 导致 ZADD 覆盖、计数偏低、限流失效;改为包级计数器跨实例递增,保证 member 唯一。
var rateLimitSeq uint64

// newRateLimiter 构造限流器(windowSecs 窗口秒,max 窗口内最大请求数)。
func newRateLimiter(rdb *redis.Client, windowSecs, max int) *rateLimiter {
	return &rateLimiter{rdb: rdb, window: time.Duration(windowSecs) * time.Second, max: max}
}

// allow 窗口内计数 < max 放行(并记录当前请求);超阈拒,返回 retryAfter 秒。
// Redis 命令异常返回 error(由调用方按 endpoint 策略 fail-open/closed)。
func (r *rateLimiter) allow(ctx context.Context, key string) (bool, int64, error) {
	now := time.Now()
	nowMs := now.UnixMilli()
	cutoff := fmt.Sprintf("%d", nowMs-r.window.Milliseconds())
	// 1. 清理窗口外过期成员
	if err := r.rdb.ZRemRangeByScore(ctx, key, "-inf", cutoff).Err(); err != nil {
		return false, 0, err
	}
	// 2. 计数当前窗口内成员
	count, err := r.rdb.ZCard(ctx, key).Result()
	if err != nil {
		return false, 0, err
	}
	// 3. 超阈拒 + 计算 Retry-After(最早成员剩余停留时间)
	if int(count) >= r.max {
		return false, r.retryAfterSec(ctx, key, nowMs), nil
	}
	// 4. 放行:ZADD 当前请求(唯一 member,包级原子 seq 保证全局唯一)
	seq := atomic.AddUint64(&rateLimitSeq, 1)
	member := fmt.Sprintf("%d-%d", nowMs, seq)
	if err := r.rdb.ZAdd(ctx, key, redis.Z{Score: float64(nowMs), Member: member}).Err(); err != nil {
		return false, 0, err
	}
	// 设置 key 过期(窗口外自动清理,避免泄漏)
	r.rdb.Expire(ctx, key, r.window)
	return true, 0, nil
}

// retryAfterSec 计算拒绝时的 Retry-After 秒 = ceil((最早成员 score + 窗口 - now)/1s),最小 1。
func (r *rateLimiter) retryAfterSec(ctx context.Context, key string, nowMs int64) int64 {
	// 取最早成员 score(按 score 升序第 1 个)
	members, err := r.rdb.ZRangeByScoreWithScores(ctx, key, &redis.ZRangeBy{Min: "-inf", Max: "+inf", Offset: 0, Count: 1}).Result()
	// 默认窗口长度(无成员或异常时)
	windowSec := int64(r.window.Seconds())
	if windowSec < 1 {
		windowSec = 1
	}
	if err != nil || len(members) == 0 {
		return windowSec
	}
	// 最早成员剩余停留 = 窗口 - (now - earliestScore)
	earliestMs := int64(members[0].Score)
	remainMs := r.window.Milliseconds() - (nowMs - earliestMs)
	if remainMs <= 0 {
		return 1
	}
	// 向上取整为秒,最小 1
	retry := (remainMs + 999) / 1000
	if retry < 1 {
		retry = 1
	}
	return retry
}

// rateLimitEntry 单接口限流策略:max 窗口内最大请求数;failClosed:Redis 异常时是否 fail-closed(429)。
type rateLimitEntry struct {
	maxPerMin  int
	failClosed bool
}

// rateLimitPolicy 按 endpoint 分级(PRD §5.3:高风险写 fail-closed;有唯一索引的 fail-open)。
var rateLimitPolicy = map[string]rateLimitEntry{
	// 高风险写(无其他守卫):Redis 异常 fail-closed(429+Retry-After:60)
	"publish":         {30, true},
	"unpublish":       {30, true},
	"copy":            {20, true},
	"save-as-template": {20, true},
	"from-template":   {20, true},
	// 有唯一索引兜底:Redis 异常 fail-open(放行+metric)
	"questionnaires.create": {60, false},
	"problems.create":       {60, false},
	// 其余写接口高频:fail-open
	"default": {120, false},
	// TST 映射预览(只读重操作,PRD §4.3.2:10 次/分钟;Redis 异常 fail-open 无数据风险)
	"tst.preview": {10, false},
}

// applyRateLimit 按策略应用限流。超阈返回 ErrorTooManyRequests(429)+Retry-After;Redis 异常按策略 fail-open/closed。
func applyRateLimit(ctx context.Context, rdb *redis.Client, endpoint, tenantKey string) error {
	entry, ok := rateLimitPolicy[endpoint]
	if !ok {
		entry = rateLimitPolicy["default"]
	}
	rl := newRateLimiter(rdb, 60, entry.maxPerMin)
	allowed, retryAfter, err := rl.allow(ctx, "que:rl:"+tenantKey+":"+endpoint)
	if err != nil {
		// Redis 异常:高风险 fail-closed(429+Retry-After:60),低风险 fail-open
		if entry.failClosed {
			return adminV1.ErrorTooManyRequests("rate limit service unavailable, retry later")
		}
		return nil
	}
	if !allowed {
		// 超阈:429 + Retry-After(信息附 retryAfter 秒)
		return adminV1.ErrorTooManyRequests("rate limit exceeded, retry after %d seconds", retryAfter)
	}
	return nil
}

// dedupKey 构造去重 key:que:dedup:{tenantId}:{clientRequestId}。
func dedupKey(tenantID, clientRequestID string) string {
	return fmt.Sprintf("que:dedup:%s:%s", tenantID, clientRequestID)
}
