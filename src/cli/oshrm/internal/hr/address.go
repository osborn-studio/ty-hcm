// Package hr 是命令行和 MCP 共用的取数入口：登录、四项查询，以及只连一个地址的网络访问。
package hr

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"oshrm/internal/reply"
)

// hostName 网址里的主机只接受普通写法，避免形近的外文字母冒充。
var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// sitePath 站内路径只接受网址里常见的字符，中文等要先由后端转成网址写法。
var sitePath = regexp.MustCompile(`^/([A-Za-z0-9._~!$&()*+,;=:@%?#-][A-Za-z0-9._~!$&()*+,;=:@%/?#-]*)?$`)

// badAddress 网址不对时的说明，不重复用户写的内容，里面可能有口令。
func badAddress() error {
	return reply.NewFault(reply.Validation, "HRM 的网址不对：要以 https:// 开头，后面只写主机名，不带路径和口令", "网址向系统管理员要")
}

// Address 核对并整理 HRM 的网址。只接受 https，本机回环地址除外。
func Address(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", badAddress()
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	// 路径只能是空的，主机要么是名字要么是网络地址。
	if strings.Trim(u.Path, "/") != "" || !hostName.MatchString(host) && ip == nil || !goodPort(u) {
		return "", badAddress()
	}
	local := host == "localhost" || ip != nil && ip.IsLoopback()
	// 明文只允许在本机试用。
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", badAddress()
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// goodPort 端口可以不写，写了就要在有效范围内。
func goodPort(u *url.URL) bool {
	if u.Port() == "" {
		return !strings.HasSuffix(u.Host, ":")
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port > 0 && port < 65536
}

// link 把后端给的站内路径拼成完整网址，不是站内路径时返回空。
func link(server string, path reply.Text) string {
	if !sitePath.MatchString(string(path)) {
		return ""
	}
	return server + string(path)
}
