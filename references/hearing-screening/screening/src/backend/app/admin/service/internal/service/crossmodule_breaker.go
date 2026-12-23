package service

import (
	"sync"
	"time"
)

// 跨模块查询熔断器(QUE/TST 共用公共组件,原 que_circuit_breaker.go 提升而来,CT-06)。
// 熔断策略:30s 窗口/10 次失败→OPEN 60s→HALF_OPEN 探测→CLOSED 恢复(QUE PRD §4.9 / TST PRD §4.10)。
// 纯逻辑无 IO 无日志:告警日志由各模块调用方 logger 承担,QUE/TST 各自实例化独立计数。
type cbState int

const (
	cbClosed   cbState = iota // CLOSED:正常(fail-closed,跨表查失败抛 500)
	cbOpen                    // OPEN:降级(允许 isUsed=false 可编辑)+告警
	cbHalfOpen                // HALF_OPEN:放行 1 次探测
)

// circuitBreaker 熔断器纯逻辑(无 IO,now 可注入测试)。
// CLOSED 状态下跨表查询连续失败达阈值 → OPEN;OPEN 满 openDuration → HALF_OPEN 放行探测;
// 探测成功 → CLOSED;探测失败 → 回 OPEN。
type circuitBreaker struct {
	window        time.Duration // 失败计数窗口
	failThreshold int           // 窗口内失败达此数 → OPEN
	openDuration  time.Duration // OPEN 持续时间
	now           func() time.Time
	mu            sync.Mutex
	failures      []time.Time // 窗口内失败时间戳
	st             cbState
	openedAt      time.Time // 进入 OPEN 时刻
}

// newCircuitBreaker 构造熔断器(windowSecs/failThreshold/openSecs)。
func newCircuitBreaker(windowSecs, failThreshold, openSecs int) *circuitBreaker {
	return &circuitBreaker{
		window:        time.Duration(windowSecs) * time.Second,
		failThreshold: failThreshold,
		openDuration:  time.Duration(openSecs) * time.Second,
		now:           time.Now,
		st:            cbClosed,
	}
}

// state 当前状态(自动清理过期失败 + OPEN→HALF_OPEN 流转)。
func (cb *circuitBreaker) state() cbState {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.currentStateLocked()
}

// currentStateLocked 调用方持锁:清理窗口外失败 + OPEN 超 openDuration 转 HALF_OPEN。
func (cb *circuitBreaker) currentStateLocked() cbState {
	now := cb.now()
	// 清理窗口外失败时间戳
	cutoff := now.Add(-cb.window)
	kept := cb.failures[:0]
	for _, f := range cb.failures {
		if f.After(cutoff) {
			kept = append(kept, f)
		}
	}
	cb.failures = kept
	// OPEN 满 openDuration → HALF_OPEN(放行探测)
	if cb.st == cbOpen && now.Sub(cb.openedAt) >= cb.openDuration {
		cb.st = cbHalfOpen
	}
	return cb.st
}

// recordFailure 记录一次失败:CLOSED/HALF_OPEN 下达阈值 → OPEN。
func (cb *circuitBreaker) recordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = append(cb.failures, cb.now())
	st := cb.currentStateLocked()
	// CLOSED 窗口内达阈值 → OPEN;HALF_OPEN 探测失败 → 回 OPEN
	if (st == cbClosed && len(cb.failures) >= cb.failThreshold) || st == cbHalfOpen {
		cb.st = cbOpen
		cb.openedAt = cb.now()
	}
}

// recordSuccess 记录一次成功:HALF_OPEN 探测成功 → CLOSED(清空失败计数)。
func (cb *circuitBreaker) recordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = nil
	cb.st = cbClosed
}

// allowDegraded 是否允许降级(OPEN 态返回 true,跨表不可用时 isUsed 降级为 false 可编辑)。
func (cb *circuitBreaker) allowDegraded() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.currentStateLocked() == cbOpen
}
