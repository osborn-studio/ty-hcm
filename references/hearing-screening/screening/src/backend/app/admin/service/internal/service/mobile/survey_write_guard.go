package mobile

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
)

// 单用户限流阈值(req/min/user,窗口 60s,PRD §5.5.3 / AC-20)
const (
	rateWindowSec = 60
	rateSubmit    = 10 // SubmitAnswers
	rateCheckIn   = 20 // CheckIn
	rateConsent   = 20 // Consent
	rateReadOnly  = 60 // ResolveActivity / GetQuestionnaire / GetResult
)

// deduper 幂等去重(SETNX,仅缓存 2xx;4xx/5xx release 释放占位;Redis 不可用 fail-open)。
type deduper struct {
	rdb *redis.Client
	ttl time.Duration
}

// newDeduper 构造去重器(ttlSec=TTL 秒)。
func newDeduper(rdb *redis.Client, ttlSec int) *deduper {
	return &deduper{rdb: rdb, ttl: time.Duration(ttlSec) * time.Second}
}

// acquire 占用幂等键(首次 true;已存在 false;Redis 异常 fail-open 放行,DB 唯一索引兜底)。
func (d *deduper) acquire(ctx context.Context, key string) (bool, error) {
	// 无 Redis:fail-open(DB 唯一索引兜底)
	if d.rdb == nil {
		return true, nil
	}
	ok, err := d.rdb.SetNX(ctx, key, "1", d.ttl).Result()
	if err != nil {
		// Redis 异常 fail-open(不阻断)
		return true, nil
	}
	return ok, nil
}

// release 释放占位(4xx/5xx 时调用,允许修正后重提)。
func (d *deduper) release(ctx context.Context, key string) error {
	if d.rdb == nil {
		return nil
	}
	// 释放失败不影响主流程
	_ = d.rdb.Del(ctx, key).Err()
	return nil
}

// rateLimiter ZSET 滑动窗口限器(窗口内成员数≥max→拒;返 retryAfter 秒)。
type rateLimiter struct {
	rdb    *redis.Client
	window time.Duration
	max    int
}

// rateLimitSeq 包级原子计数器,保证 ZSET member 全局唯一。
// 关键:同毫秒并发时若 member 仅用时间戳会碰撞→ZADD 覆盖→计数偏低→限流失效;
// 改为包级计数器跨实例递增保证唯一(照抄 QUE que_idempotency.go)。
var rateLimitSeq uint64

// newRateLimiter 构造限器。
func newRateLimiter(rdb *redis.Client, windowSec, max int) *rateLimiter {
	return &rateLimiter{rdb: rdb, window: time.Duration(windowSec) * time.Second, max: max}
}

// allow 判定是否放行(ok=true 放行;false 超阈,retryAfterSec 为窗口剩余秒)。
// check-then-add:超阈时不写入(不放行请求不计入窗口);Redis 异常 fail-open。
func (rl *rateLimiter) allow(ctx context.Context, key string) (bool, int, error) {
	// 无 Redis:fail-open
	if rl.rdb == nil {
		return true, 0, nil
	}
	nowMs := time.Now().UnixMilli()
	cutoff := fmt.Sprintf("%d", nowMs-rl.window.Milliseconds())
	// 1. 清窗口外过期成员
	if err := rl.rdb.ZRemRangeByScore(ctx, key, "-inf", cutoff).Err(); err != nil {
		return true, 0, nil // fail-open
	}
	// 2. 计数当前窗口内成员
	count, err := rl.rdb.ZCard(ctx, key).Result()
	if err != nil {
		return true, 0, nil // fail-open
	}
	// 3. 超阈拒(retryAfter=窗口剩余秒,嵌 message 非 HTTP 头,F13/RR-T01)
	if int(count) >= rl.max {
		return false, int(rl.window.Seconds()), nil
	}
	// 4. 放行:ZADD 当前请求(唯一 member,包级原子 seq 防同毫秒碰撞)
	seq := atomic.AddUint64(&rateLimitSeq, 1)
	member := fmt.Sprintf("%d-%d", nowMs, seq)
	if err := rl.rdb.ZAdd(ctx, key, redis.Z{Score: float64(nowMs), Member: member}).Err(); err != nil {
		return true, 0, nil // fail-open
	}
	// key 过期(窗口×2,防无限增长)
	_ = rl.rdb.Expire(ctx, key, rl.window*2).Err()
	return true, 0, nil
}

// tooManyRequests 便捷构造 429(retryAfter 秒嵌 message,对齐 QUE que_idempotency.go)。
func tooManyRequests(endpoint string, retryAfterSec int) error {
	return mobileV1.ErrorTooManyRequests("rate limit exceeded on %s, retry after %d seconds", endpoint, retryAfterSec)
}
