// 组合规则只用文档保留地址和合成名称验证。
package throttle

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fromAddr 构造带来源地址的请求上下文。
func fromAddr(t *testing.T, text string) context.Context {
	t.Helper()
	return With(t.Context(), netip.MustParseAddr(text))
}

// loginTimes 连续登记口令错误，返回获准核对口令的次数。
func loginTimes(ctx context.Context, g *Gate, account string, times int) int {
	passed := 0
	for range times {
		if _, ok := g.Login(ctx, account); ok {
			passed++
		}
	}
	return passed
}

// TestGateOtherSource 他人从别的地址输错，不影响本人所在地址。
func TestGateOtherSource(t *testing.T) {
	g := NewGate(newTestClock().now)
	attacker, owner := fromAddr(t, "198.51.100.1"), fromAddr(t, "203.0.113.1")
	separate(g.pair, pairKey(attacker, "owner"), pairKey(owner, "owner"))
	require.Equal(t, 10, loginTimes(attacker, g, "owner", 20))
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
}

// TestGateAccountTotal 换地址反复试同一账号，合计到五十次才挡，且不额外延长本人等待。
func TestGateAccountTotal(t *testing.T) {
	clock := newTestClock()
	g := NewGate(clock.now)
	owner := fromAddr(t, "203.0.113.1")
	others := []string{"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4", "198.51.100.5"}
	keys := []string{pairKey(owner, "owner")}
	for _, text := range others {
		keys = append(keys, pairKey(fromAddr(t, text), "owner"))
	}
	separate(g.pair, keys...)
	for _, text := range others {
		require.Equal(t, 10, loginTimes(fromAddr(t, text), g, "owner", 11))
	}
	// 合计已满时本人的重试不能再占用自己地址的次数。
	clock.advance(10 * time.Minute)
	require.Zero(t, loginTimes(owner, g, "owner", 20))
	wait, ok := g.Login(owner, "owner")
	require.False(t, ok)
	require.Equal(t, 5*time.Minute, wait)
	clock.advance(5 * time.Minute)
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
}

// TestGateUnknownSource 取不到来源时账号规则仍生效，来源合计不误伤全员。
func TestGateUnknownSource(t *testing.T) {
	g := NewGate(newTestClock().now)
	require.Equal(t, 10, loginTimes(t.Context(), g, "owner", 11))
	for range 1000 {
		_, ok := g.Visit(t.Context())
		require.True(t, ok)
	}
}

// TestGateVisitTotal 同一地址每分钟合计三百次，一分钟后恢复，其他地址不受影响。
func TestGateVisitTotal(t *testing.T) {
	clock := newTestClock()
	g := NewGate(clock.now)
	busy, other := fromAddr(t, "198.51.100.1"), fromAddr(t, "203.0.113.1")
	busyAddr, _ := From(busy)
	otherAddr, _ := From(other)
	separate(g.source, sourceKey(busyAddr), sourceKey(otherAddr))
	for range 300 {
		_, ok := g.Visit(busy)
		require.True(t, ok)
	}
	wait, ok := g.Visit(busy)
	require.False(t, ok)
	require.Equal(t, time.Minute, wait)
	// 其他地址照常，原地址等满一分钟后恢复。
	_, ok = g.Visit(other)
	require.True(t, ok)
	clock.advance(time.Minute)
	_, ok = g.Visit(busy)
	require.True(t, ok)
}

// TestGateLoginPassed 登录成功清掉本地址的错误，账号合计只退回这一次。
func TestGateLoginPassed(t *testing.T) {
	g := NewGate(newTestClock().now)
	owner := fromAddr(t, "203.0.113.1")
	others := []string{"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4"}
	keys := []string{pairKey(owner, "owner")}
	for _, text := range others {
		keys = append(keys, pairKey(fromAddr(t, text), "owner"))
	}
	separate(g.pair, keys...)
	require.Equal(t, 10, loginTimes(owner, g, "owner", 10))
	g.LoginPassed(owner, "owner")
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
	// 合计已有十九次错误，其余地址共剩三十一次。
	passed := 0
	for _, text := range others {
		passed += loginTimes(fromAddr(t, text), g, "owner", 10)
	}
	require.Equal(t, 31, passed)
}

// TestGateLoginRefund 依赖故障退回两条规则的占用，不把人锁住。
func TestGateLoginRefund(t *testing.T) {
	g := NewGate(newTestClock().now)
	owner := fromAddr(t, "203.0.113.1")
	for range 100 {
		_, ok := g.Login(owner, "owner")
		require.True(t, ok)
		g.LoginRefund(owner, "owner")
	}
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
}

// TestGateTicket 每个票号独立计数，成功或依赖故障时退回。
func TestGateTicket(t *testing.T) {
	g := NewGate(newTestClock().now)
	separate(g.ticket, "7", "8")
	for range 10 {
		_, ok := g.Ticket("7")
		require.True(t, ok)
	}
	wait, ok := g.Ticket("7")
	require.False(t, ok)
	require.Equal(t, 15*time.Minute, wait)
	_, ok = g.Ticket("8")
	require.True(t, ok)
	// 退回一次后只多得一次。
	g.TicketRefund("7")
	_, ok = g.Ticket("7")
	require.True(t, ok)
	_, ok = g.Ticket("7")
	require.False(t, ok)
}

// TestGateIPv6Network 同一网段内更换地址仍算同一来源。
func TestGateIPv6Network(t *testing.T) {
	g := NewGate(newTestClock().now)
	first, moved := fromAddr(t, "2001:db8:1:1::1"), fromAddr(t, "2001:db8:1:1:ffff::9")
	other := fromAddr(t, "2001:db8:1:2::1")
	separate(g.pair, pairKey(first, "owner"), pairKey(other, "owner"))
	require.Equal(t, 10, loginTimes(first, g, "owner", 11))
	require.Zero(t, loginTimes(moved, g, "owner", 1))
	require.Equal(t, 1, loginTimes(other, g, "owner", 1))
}

// TestGateReset 用凭据设密码与登录分开计，规则相同。设好以后本地址之前输错旧密码的次数一并清掉。
func TestGateReset(t *testing.T) {
	g := NewGate(newTestClock().now)
	owner := fromAddr(t, "203.0.113.1")
	separate(g.pair, pairKey(owner, "owner"), pairKey(owner, resetKey("owner")), pairKey(owner, resetKey("other")))
	// 登录次数已经用完，仍可以用凭据。
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
	for range 9 {
		_, ok := g.Reset(owner, "owner")
		require.True(t, ok)
	}
	// 依赖故障退回以后还剩一次。
	_, ok := g.Reset(owner, "owner")
	require.True(t, ok)
	g.ResetRefund(owner, "owner")
	_, ok = g.Reset(owner, "owner")
	require.True(t, ok)
	_, ok = g.Reset(owner, "owner")
	require.False(t, ok)
	// 别的登录名不受影响。
	_, ok = g.Reset(owner, "other")
	require.True(t, ok)
	g.ResetPassed(owner, "owner")
	require.Equal(t, 10, loginTimes(owner, g, "owner", 11))
}

// TestGateResetOthers 凭据猜不中，不按账号合计限制，别人乱试挡不住本人。同一来源另有更低的上限。
func TestGateResetOthers(t *testing.T) {
	g := NewGate(newTestClock().now)
	for i := range 8 {
		other := fromAddr(t, fmt.Sprintf("203.0.113.%d", i+2))
		for range 10 {
			_, ok := g.Reset(other, "owner")
			require.True(t, ok)
		}
	}
	_, ok := g.Reset(fromAddr(t, "203.0.113.1"), "owner")
	require.True(t, ok)
	// 每次都要算一次散列，换着登录名试也要停。
	busy := fromAddr(t, "203.0.113.20")
	for i := range resetRule.Limit {
		_, ok = g.Reset(busy, fmt.Sprint("name-", i))
		require.True(t, ok)
	}
	wait, ok := g.Reset(busy, "another")
	require.False(t, ok)
	require.Positive(t, wait)
}
