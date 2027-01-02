// Package throttle 在本进程内存中限制免登录接口的尝试次数。
// 只用标准库，不落库，不写日志，重启后清零，只适用于单实例。
package throttle

import (
	"hash/maphash"
	"math"
	"sync"
	"time"
)

// slotCount 每条规则的固定格数，须为 2 的整数次幂。每格 16 字节，一条规则约 1 MiB。
const slotCount = 1 << 16

// Rule 一条限制。
type Rule struct {
	Limit  int32         // 一个窗口内允许占用的次数。
	Window time.Duration // 从窗口内第一次占用起算的长度。
}

// slot 一格计数，不保存账号、票号、地址及其摘要。
type slot struct {
	until time.Duration // 本窗口结束时刻，相对于限制器的建立时刻。
	used  int32         // 本窗口已占用的次数。
}

// Limiter 按随机种子把键落到固定格，内存不随键的数量增长，也没有淘汰。
//
// 取舍：两个键偶尔同格时合并计数，只会更早受限，不会多放行。
// 大量不同键把格子占满时，新键同样受限而不放开，窗口结束后自动恢复。
// 种子每次启动随机生成，外部无法挑选与某人同格的名称。
type Limiter struct {
	rule  Rule             // 本条限制。
	now   func() time.Time // 可注入的时钟。
	base  time.Time        // 建立时刻，用单调时钟计时，不受系统校时影响。
	seed  maphash.Seed     // 本次启动的随机种子。
	mu    sync.Mutex       // 保护全部格子。
	slots [slotCount]slot  // 固定计数格。
}

// New 建立一条限制，构造后不得复制。
func New(rule Rule, now func() time.Time) *Limiter {
	return &Limiter{rule: rule, now: now, base: now(), seed: maphash.MakeSeed()}
}

// cell 键只参与一次带种子的散列，不保留原文。
func (l *Limiter) cell(key string) *slot {
	return &l.slots[maphash.String(l.seed, key)&(slotCount-1)]
}

// Take 先占一次。满额时返回距窗口结束的时长，被拒绝的请求不计数，也不延长等待。
// 窗口固定从第一次占用起算，跨越两个窗口的短时间内最多可用到两倍次数。
func (l *Limiter) Take(key string) (time.Duration, bool) {
	cell := l.cell(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	elapsed := l.now().Sub(l.base)
	// 上一窗口结束后才重新计数。
	if elapsed >= cell.until {
		*cell = slot{until: elapsed + l.rule.Window}
	}
	// 已满只等待，不占用。
	if cell.used >= l.rule.Limit {
		return cell.until - elapsed, false
	}
	cell.used++
	return 0, true
}

// Refund 退回一次占用，最多退到零。
func (l *Limiter) Refund(key string) {
	cell := l.cell(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	// 退到零时一并结束窗口，下一次占用重新起算。
	if cell.used <= 1 {
		*cell = slot{}
		return
	}
	cell.used--
}

// Reset 清掉这个键的全部占用。
func (l *Limiter) Reset(key string) {
	cell := l.cell(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	*cell = slot{}
}

// Seconds 把等待时长换算为 Retry-After 的整秒数，向上取整，至少一秒。
func Seconds(wait time.Duration) int {
	return max(1, int(math.Ceil(wait.Seconds())))
}
