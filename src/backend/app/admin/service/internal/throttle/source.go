// 来源地址只在内存中用于计数，属于个人信息，不得写入日志。
package throttle

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// forwardedHeader 代理依次追加来访地址的请求头。
const forwardedHeader = "X-Forwarded-For"

// errProxies 代理网段写错或放开全部地址，启动时拒绝。
var errProxies = errors.New("代理网段只接受逗号分隔的网段，且不能包含全部地址")

// addrKey 来源地址在上下文中的私有键。
type addrKey struct{}

// ParseProxies 读取逗号分隔的代理网段。空值表示不信任任何转发头。
// 网段只应包含代理自己的地址，范围内的其他机器都能伪造来源。
func ParseProxies(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []netip.Prefix
	// 任何一段无效都整体拒绝，不能悄悄忽略。
	for _, text := range strings.Split(raw, ",") {
		prefix, err := parseProxy(strings.TrimSpace(text))
		if err != nil {
			return nil, err
		}
		out = append(out, prefix)
	}
	return out, nil
}

// parseProxy 统一 IPv4 映射写法后再核对范围。
func parseProxy(text string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		return netip.Prefix{}, errProxies
	}
	addr, bits := prefix.Addr(), prefix.Bits()
	// 映射网段换算为对应的 IPv4 网段，否则与还原后的地址对不上。
	if addr.Is4In6() && bits >= 96 {
		addr, bits = addr.Unmap(), bits-96
	}
	// 覆盖全部地址等于信任任何人的转发头。
	if bits == 0 {
		return netip.Prefix{}, errProxies
	}
	return netip.PrefixFrom(addr, bits).Masked(), nil
}

// trustedAddr 判断地址是否属于已配置的代理。
func trustedAddr(trusted []netip.Prefix, addr netip.Addr) bool {
	return slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(addr) })
}

// plainAddr 去掉 IPv4 映射和区域标识，同一地址只有一种写法。
func plainAddr(addr netip.Addr) netip.Addr {
	return addr.Unmap().WithZone("")
}

// Resolve 只有直接来访者是已配置的代理时才读转发头，否则返回连接地址。
func Resolve(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	direct := plainAddr(peer.Addr())
	// 不是代理发来的请求，转发头可以随意填写，一律不读。
	if !trustedAddr(trusted, direct) {
		return direct, true
	}
	// 多个同名头按出现顺序等同于逗号相连。
	return walkBack(strings.Join(r.Header.Values(forwardedHeader), ","), direct, trusted)
}

// walkBack 从右往左跳过代理地址，返回第一个不是代理的地址，左侧自带的值不会被采用。
// 全部是代理时返回最左边的地址，途中遇到无法识别的值时视为取不到。
func walkBack(hops string, nearest netip.Addr, trusted []netip.Prefix) (netip.Addr, bool) {
	// 逐段截取而不整体拆分，超长的头不会成倍占用内存。
	for hops != "" {
		cut := strings.LastIndexByte(hops, ',')
		text := strings.TrimSpace(hops[cut+1:])
		hops = hops[:max(cut, 0)]
		// 空段不携带信息。
		if text == "" {
			continue
		}
		addr, err := netip.ParseAddr(text)
		if err != nil {
			return netip.Addr{}, false
		}
		// 代理只为它的直接来访者作证，更左边的内容不可信。
		if nearest = plainAddr(addr); !trustedAddr(trusted, nearest) {
			return nearest, true
		}
	}
	return nearest, true
}

// Identify 返回可以用来计数的来源。本机和代理自己的地址代表不了某个人，
// 拿来计数会让所有人共用一份次数，因此视为取不到。
func Identify(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	addr, ok := Resolve(r, trusted)
	if !ok || addr.IsLoopback() || trustedAddr(trusted, addr) {
		return netip.Addr{}, false
	}
	return addr, true
}

// With 把已判定的来源按统一写法放入请求上下文。
func With(ctx context.Context, addr netip.Addr) context.Context {
	return context.WithValue(ctx, addrKey{}, plainAddr(addr))
}

// From 读取本次请求的来源，没有放入有效地址时返回假。
func From(ctx context.Context) (netip.Addr, bool) {
	addr, _ := ctx.Value(addrKey{}).(netip.Addr)
	return addr, addr.IsValid()
}
