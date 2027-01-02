// 固定格计数用可推进的时钟验证，不等待真实时间。
package throttle

import (
	"hash/maphash"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testRule 与账号加来源的正式限制一致。
var testRule = Rule{Limit: 10, Window: 15 * time.Minute}

// testClock 由用例推进的时钟。
type testClock struct {
	at time.Time // 当前时刻。
}

// newTestClock 固定起点，避免结果依赖运行时刻。
func newTestClock() *testClock {
	return &testClock{at: time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)}
}

// now 返回用例设定的时刻。
func (c *testClock) now() time.Time { return c.at }

// advance 推进时钟。
func (c *testClock) advance(d time.Duration) { c.at = c.at.Add(d) }

// takeTimes 连续占用，返回获准的次数。
func takeTimes(l *Limiter, key string, times int) int {
	passed := 0
	for range times {
		if _, ok := l.Take(key); ok {
			passed++
		}
	}
	return passed
}

// separate 更换随机种子，直到各键落在不同格，排除偶然同格对用例的干扰。
func separate(l *Limiter, keys ...string) {
	for {
		seen := make(map[*slot]bool, len(keys))
		for _, key := range keys {
			seen[l.cell(key)] = true
		}
		if len(seen) == len(keys) {
			return
		}
		l.seed = maphash.MakeSeed()
	}
}

// TestLimiterWindow 满额后只等到本窗口结束，被拒绝的请求不延长等待。
func TestLimiterWindow(t *testing.T) {
	clock := newTestClock()
	l := New(testRule, clock.now)
	require.Equal(t, 10, takeTimes(l, "a", 10))
	clock.advance(14 * time.Minute)
	// 反复重试后剩余时间仍按第一次占用计算。
	require.Zero(t, takeTimes(l, "a", 100))
	wait, ok := l.Take("a")
	require.False(t, ok)
	require.Equal(t, time.Minute, wait)
	clock.advance(time.Minute)
	require.Equal(t, 10, takeTimes(l, "a", 11))
}

// TestLimiterManyNames 大量不同名称不分配内存，也不会释放已受限的键。
func TestLimiterManyNames(t *testing.T) {
	clock := newTestClock()
	l := New(testRule, clock.now)
	require.Equal(t, 10, takeTimes(l, "victim", 11))
	names := make([]string, 200_000)
	for i := range names {
		names[i] = "spray-" + strconv.Itoa(i)
	}
	next := 0
	// AllocsPerRun 会先多执行一次作为预热。
	allocs := testing.AllocsPerRun(len(names)-1, func() {
		l.Take(names[next])
		next++
	})
	require.Zero(t, allocs)
	require.Len(t, l.slots, slotCount)
	// 受限的键和新键都没有因此放开。
	require.Zero(t, takeTimes(l, "victim", 1))
	require.LessOrEqual(t, takeTimes(l, "newcomer", 100), 10)
}

// TestLimiterSaturated 全部格子占满时拒绝新键，窗口结束后自动恢复。
func TestLimiterSaturated(t *testing.T) {
	clock := newTestClock()
	l := New(testRule, clock.now)
	for i := range l.slots {
		l.slots[i] = slot{until: testRule.Window, used: testRule.Limit}
	}
	wait, ok := l.Take("newcomer")
	require.False(t, ok)
	require.Equal(t, testRule.Window, wait)
	clock.advance(testRule.Window)
	require.Equal(t, 10, takeTimes(l, "newcomer", 11))
}

// TestLimiterConcurrent 并发占用不能超过上限，也不能少给。
func TestLimiterConcurrent(t *testing.T) {
	l := New(testRule, newTestClock().now)
	var passed atomic.Int64
	var group sync.WaitGroup
	for range 200 {
		group.Go(func() {
			if _, ok := l.Take("a"); ok {
				passed.Add(1)
			}
		})
	}
	group.Wait()
	require.EqualValues(t, 10, passed.Load())
}

// TestLimiterRefund 退回只抵消已占用的次数，不会积攒出额外次数。
func TestLimiterRefund(t *testing.T) {
	clock := newTestClock()
	l := New(testRule, clock.now)
	for range 5 {
		l.Refund("a")
	}
	require.Equal(t, 10, takeTimes(l, "a", 11))
	l.Refund("a")
	require.Equal(t, 1, takeTimes(l, "a", 2))
	// 过期窗口的退回不影响新窗口。
	clock.advance(testRule.Window)
	l.Refund("a")
	require.Equal(t, 10, takeTimes(l, "a", 11))
}

// TestLimiterEmptyWindow 退到零以后，窗口从下一次占用重新起算。
func TestLimiterEmptyWindow(t *testing.T) {
	clock := newTestClock()
	l := New(testRule, clock.now)
	require.Equal(t, 1, takeTimes(l, "a", 1))
	l.Refund("a")
	clock.advance(14 * time.Minute)
	require.Equal(t, 10, takeTimes(l, "a", 10))
	wait, ok := l.Take("a")
	require.False(t, ok)
	require.Equal(t, 15*time.Minute, wait)
}

// TestLimiterReset 清零后重新得到完整次数。
func TestLimiterReset(t *testing.T) {
	l := New(testRule, newTestClock().now)
	require.Equal(t, 9, takeTimes(l, "a", 9))
	l.Reset("a")
	require.Equal(t, 10, takeTimes(l, "a", 11))
}

// TestSeconds 等待秒数向上取整，至少为一秒。
func TestSeconds(t *testing.T) {
	for wait, want := range map[time.Duration]int{0: 1, time.Millisecond: 1, 1200 * time.Millisecond: 2, 15 * time.Minute: 900} {
		require.Equal(t, want, Seconds(wait))
	}
}
