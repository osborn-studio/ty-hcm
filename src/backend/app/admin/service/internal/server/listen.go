// 监听地址默认只对本机开放，放到网关后面时由 PLAT_LISTEN_ADDR 明确指定。
package server

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// errListen 只说明涉及的变量，不回显填写的地址。
var errListen = errors.New("PLAT_LISTEN_ADDR 须为完整的 IP 和端口，只能用于目录、整合或账套模式，对本机以外监听时须同时设置 PLAT_TRUSTED_PROXY")

// listenAddress 取正式启动的监听地址，没有设置 PLAT_LISTEN_ADDR 时保持原来的本机规则。
func listenAddress(env func(string) string, directory bool) (string, error) {
	raw := env("PLAT_LISTEN_ADDR")
	if raw == "" {
		return localAddress(env, directory), nil
	}
	at, err := netip.ParseAddrPort(raw)
	// 不收主机名、随机端口和网卡区域。旧模式没有账套隔离，不允许改监听地址。
	if err != nil || at.Port() == 0 || at.Addr().Zone() != "" || !directory {
		return "", errListen
	}
	// 对本机以外开放时必须说明信任哪个代理，网段内容由来源判定一处解析。
	if !at.Addr().IsLoopback() && strings.TrimSpace(env("PLAT_TRUSTED_PROXY")) == "" {
		return "", errListen
	}
	return at.String(), nil
}

// localAddress 只监听本机，目录类模式可用 PLAT_DIRECTORY_PORT 改端口，写错时沿用原端口。
func localAddress(env func(string) string, directory bool) string {
	if directory {
		// 无效或为零的端口保持原有的静默回退。
		if port, err := strconv.ParseUint(env("PLAT_DIRECTORY_PORT"), 10, 16); err == nil && port > 0 {
			return "127.0.0.1:" + strconv.FormatUint(port, 10)
		}
	}
	return "127.0.0.1:7788"
}
