package service

import (
	"context"
	"strconv"

	kratosTransport "github.com/go-kratos/kratos/v2/transport"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/redis/go-redis/v9"

	"go-wind-admin/pkg/middleware/auth"
)

// writeGuard QUE 写接口前置守卫:防刷限流(滑动窗口)+ 幂等去重(SETNX),PRD §5.3。
// rdb 为 nil 时进入降级模式(跳过限流/去重,放行核心写路径)。
type writeGuard struct {
	rdb   *redis.Client
	dedup *deduper
}

// newWriteGuard 构造写守卫(dedup TTL 10min);rdb 为 nil 返回 nil(降级模式)。
func newWriteGuard(rdb *redis.Client) *writeGuard {
	// Redis 缺失:降级,返回 nil 守卫(各方法容忍 nil 接收者)
	if rdb == nil {
		return nil
	}
	return &writeGuard{rdb: rdb, dedup: newDeduper(rdb, 600)}
}

// before 写处理前置:防刷限流(按 endpoint 策略)+ 幂等去重(有 clientRequestID 时)。
// 返回 repeat=true 表示重复请求(调用方幂等返回空成功);dedupKey 非空表示已占位(失败须 release);err 非空直接返回。
func (g *writeGuard) before(ctx context.Context, endpoint, tenantKey, clientRequestID string) (repeat bool, dk string, err error) {
	// 降级模式:跳过限流与去重
	if g == nil {
		return false, "", nil
	}
	// 1. 防刷限流(超阈 429;Redis 异常按 endpoint 策略 fail-open/closed)
	if err = applyRateLimit(ctx, g.rdb, endpoint, tenantKey); err != nil {
		return false, "", err
	}
	// 2. 幂等去重(有 clientRequestID 时;命中返回重复,首次返回占位 key)
	return g.acquireDedup(ctx, tenantKey, clientRequestID)
}

// acquireDedup 幂等占位(SETNX);无 clientRequestID 不去重,命中返回重复,首次返回占位 key。
func (g *writeGuard) acquireDedup(ctx context.Context, tenantKey, clientRequestID string) (repeat bool, dk string, err error) {
	// 无 clientRequestId → 仅限流,不占位
	if clientRequestID == "" {
		return false, "", nil
	}
	key := dedupKey(tenantKey, clientRequestID)
	// SETNX;命中表示 TTL 内重复 → 幂等接受;首次 → 返回占位 key(供失败释放,仅缓存 2xx)
	if ok, _ := g.dedup.acquire(ctx, key); !ok {
		return true, "", nil
	}
	return false, key, nil
}

// release 释放 dedup 占位(写处理失败时调用,使客户端可重试;PRD:仅缓存 2xx)。
func (g *writeGuard) release(ctx context.Context, dk string) {
	// 降级模式或无 key → 跳过
	if g == nil || dk == "" {
		return
	}
	// 删除占位 key,允许客户端重试(4xx/5xx 不缓存)
	g.rdb.Del(ctx, dk)
}

// clientRequestIDFromContext 从 kratos HTTP transport 请求头取 X-Client-Request-Id(幂等键)。
func clientRequestIDFromContext(ctx context.Context) string {
	// 取服务端 transport(由 kratos HTTP 中间件注入)
	tr, ok := kratosTransport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	// 断言为 HTTP transport 取请求头(参照 logging/utils.go 既有模式)
	htr, ok := tr.(*khttp.Transport)
	if !ok {
		return ""
	}
	return htr.RequestHeader().Get("X-Client-Request-Id")
}

// tenantKeyFromCtx 取操作人租户字符串(供 dedup/ratelimit 隔离;平台 admin/无 token 为 0 共享桶)。
func tenantKeyFromCtx(ctx context.Context) string {
	// 取操作人(已由 auth 中间件注入)
	op, err := auth.FromContext(ctx)
	if err != nil || op == nil {
		return "0"
	}
	return strconv.FormatUint(uint64(op.GetTenantId()), 10)
}
