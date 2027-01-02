// Package feishu 负责飞书身份核实、一次性校验值、绑定页凭据和绑定记录。
// 身份只信服务器向飞书查到的结果，不按姓名或手机号匹配，也不建账号。
package feishu

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// 只读取下面六个环境变量。飞书接口地址写死在 client.go，不在此列。
const (
	envSwitch    = "PLAT_FEISHU_LOGIN"      // 1 开启，其他都算关闭。
	envAppID     = "PLAT_FEISHU_APP_ID"     // 应用编号。
	envSecret    = "PLAT_FEISHU_APP_SECRET" // 应用密钥，只从服务器环境读取。
	envTenantKey = "PLAT_FEISHU_TENANT_KEY" // 允许的飞书企业。
	envTenantID  = "PLAT_FEISHU_TENANT_ID"  // 对应的 HR 企业编号。
	envPublicURL = "PLAT_PUBLIC_URL"        // 对外网址，回调地址由它拼出。
)

// callbackPath 浏览器授权后的固定回调路径，与飞书后台登记的一致。
const callbackPath = "/feishu/callback"

// Secret 应用密钥。任何格式化输出都只显示固定文字，避免随配置进入日志。
type Secret string

// Format 接管全部格式化写法，包括十六进制。
func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "已隐藏") }

// Config 一份已经核对过的配置，缺项时不会产生。
type Config struct {
	AppID     string // 应用编号，不是机密。
	Secret    Secret // 应用密钥。
	TenantKey string // 允许的飞书企业，登录时逐字比对。
	TenantID  uint32 // 对应的 HR 企业。
	PublicURL string // 对外网址，不含结尾斜杠。
}

// LoadConfig 读取开关和配置。返回的变量名非空时不得开启，调用方只能记录变量名，不能记录内容。
func LoadConfig(env func(string) string) (Config, []string) {
	// 没有开启时不再检查其余各项，避免给出误导的缺项提示。
	if env(envSwitch) != "1" {
		return Config{}, []string{envSwitch}
	}
	cfg := Config{AppID: env(envAppID), Secret: Secret(env(envSecret)), TenantKey: env(envTenantKey)}
	id, err := strconv.ParseUint(env(envTenantID), 10, 32)
	cfg.TenantID = uint32(id)
	address, ok := siteRoot(env(envPublicURL))
	cfg.PublicURL = address
	// 一次列出全部不合格的变量名。
	bad := unfit([]setting{{envAppID, filled(cfg.AppID)}, {envSecret, filled(string(cfg.Secret))}, {envTenantKey, filled(cfg.TenantKey)},
		{envTenantID, err == nil && id > 0}, {envPublicURL, ok}})
	if len(bad) > 0 {
		return Config{}, bad
	}
	return cfg, nil
}

// setting 一个变量的检查结果。
type setting struct {
	name string // 变量名。
	ok   bool   // 是否合格。
}

// unfit 挑出不合格的变量名。
func unfit(items []setting) []string {
	var bad []string
	for _, item := range items {
		// 只收变量名，不收内容。
		if !item.ok {
			bad = append(bad, item.name)
		}
	}
	return bad
}

// filled 空值和首尾带空白都算没有填好，多半是录入时多复制了字符。
func filled(value string) bool { return value != "" && strings.TrimSpace(value) == value }

// siteRoot 只接受站点根地址。除本机联调外必须是 https，否则登录码会明文经过网络。
func siteRoot(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Path != "" && u.Path != "/" || u.User != nil || strings.ContainsAny(raw, "?# ") {
		return "", false
	}
	// 回环地址只在本机可达，没有证书也不会泄露。
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

// loopback 判断是否为本机地址，形似本机的域名不算。
func loopback(host string) bool {
	addr, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && addr.IsLoopback()
}

// callback 浏览器方式的回调地址，只由服务器配置决定，不接受页面传入。
func (c Config) callback() string { return c.PublicURL + callbackPath }

// providerPrefix 所有飞书应用共用的平台标识前缀，会话复查按它识别飞书绑定。
const providerPrefix = "feishu-"

// provider 绑定记录的平台标识，带应用编号摘要，测试应用和正式应用互不相认。
func (c Config) provider() string {
	return providerPrefix + Digest(c.AppID)[:12]
}

// Digest 外部编号写入业务记录前取摘要，记录里不留原文。
func Digest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }
