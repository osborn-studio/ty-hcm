// 登录、续期和激活共用的组合规则。
package throttle

import (
	"context"
	"net/netip"
	"time"
)

// 免登录接口的固定限制。
var (
	pairRule    = Rule{Limit: 10, Window: 15 * time.Minute} // 同一账号加同一来源的口令错误。
	accountRule = Rule{Limit: 50, Window: 15 * time.Minute} // 同一账号不分来源的口令错误。
	sourceRule  = Rule{Limit: 300, Window: time.Minute}     // 同一来源的登录、续期和激活合计。
	ticketRule  = Rule{Limit: 10, Window: 15 * time.Minute} // 同一激活票据号的失败。
	resetRule   = Rule{Limit: 30, Window: time.Minute}      // 同一来源用重置凭据设密码，每次都要算一次散列。
)

// Gate 组合五条限制，只给出是否放行和等待时长，不知道账号是否存在。
type Gate struct {
	pair    *Limiter // 账号加来源。
	account *Limiter // 账号合计。
	source  *Limiter // 来源合计。
	ticket  *Limiter // 激活票据号。
	reset   *Limiter // 来源用重置凭据。
}

// NewGate 每个进程建立一份，时钟由调用方注入。
func NewGate(now func() time.Time) *Gate {
	return &Gate{pair: New(pairRule, now), account: New(accountRule, now), source: New(sourceRule, now),
		ticket: New(ticketRule, now), reset: New(resetRule, now)}
}

// sourceKey IPv6 按 /64 网段合并，避免同一台设备更换后半段地址绕开限制。
func sourceKey(addr netip.Addr) string {
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// pairKey 来源写在前面且不含零字节，任何账号名都不会与其他组合混淆。
// 取不到来源时使用空来源，这条规则仍然生效。
func pairKey(ctx context.Context, account string) string {
	source := ""
	if addr, ok := From(ctx); ok {
		source = sourceKey(addr)
	}
	return source + "\x00" + account
}

// Visit 占用一次来源合计。
func (g *Gate) Visit(ctx context.Context) (time.Duration, bool) { return g.source.TakeSource(ctx) }

// TakeSource 按来源地址占用一次。取不到来源时不按地址限制，避免所有人共用一份次数。
func (l *Limiter) TakeSource(ctx context.Context) (time.Duration, bool) {
	addr, ok := From(ctx)
	if !ok {
		return 0, true
	}
	return l.Take(sourceKey(addr))
}

// Login 核对口令前先占用账号的两条限制，任何一条已满都不得核对口令。
func (g *Gate) Login(ctx context.Context, account string) (time.Duration, bool) {
	pair := pairKey(ctx, account)
	if wait, ok := g.pair.Take(pair); !ok {
		return wait, false
	}
	wait, ok := g.account.Take(account)
	// 合计已满时没有核对口令，退回本地址的占用，避免本人重试后等得更久。
	if !ok {
		g.pair.Refund(pair)
	}
	return wait, ok
}

// LoginPassed 口令正确后清掉本地址的错误次数。
// 账号合计只退回这一次，否则本人每次登录都会替正在试口令的其他地址清零。
func (g *Gate) LoginPassed(ctx context.Context, account string) {
	g.pair.Reset(pairKey(ctx, account))
	g.account.Refund(account)
}

// LoginRefund 依赖故障等与口令无关的失败退回两条限制的占用。
func (g *Gate) LoginRefund(ctx context.Context, account string) {
	g.pair.Refund(pairKey(ctx, account))
	g.account.Refund(account)
}

// Ticket 核对激活票据前先占用一次，票号由调用方先规范化。
func (g *Gate) Ticket(number string) (time.Duration, bool) {
	return g.ticket.Take(number)
}

// TicketRefund 激活成功或依赖故障时退回一次。
func (g *Gate) TicketRefund(number string) {
	g.ticket.Refund(number)
}

// resetKey 用重置凭据设密码单独计数，与同名的登录错误分开。
func resetKey(account string) string { return "\x00reset\x00" + account }

// Reset 核对重置凭据前先占用次数，与登录分开计：忘记密码的人往往已经把登录次数用完。
// 凭据是随机数猜不中，所以不设账号合计，否则别人乱试就能让本人一直用不了。
func (g *Gate) Reset(ctx context.Context, account string) (time.Duration, bool) {
	if wait, ok := g.reset.TakeSource(ctx); !ok {
		return wait, false
	}
	return g.pair.Take(pairKey(ctx, resetKey(account)))
}

// ResetPassed 设好新密码后，本地址之前输错旧密码的次数一并清掉，马上可以登录。
func (g *Gate) ResetPassed(ctx context.Context, account string) {
	g.pair.Reset(pairKey(ctx, resetKey(account)))
	g.pair.Reset(pairKey(ctx, account))
}

// ResetRefund 依赖故障没有得出结论，退回本次占用。
func (g *Gate) ResetRefund(ctx context.Context, account string) {
	g.pair.Refund(pairKey(ctx, resetKey(account)))
}
