// 开关和配置缺一不可，缺失时只报变量名，密钥不随格式化输出。
package feishu

import (
	"crypto/rand"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
)

// fullEnv 一份齐全的合成配置。
func fullEnv() map[string]string {
	return map[string]string{
		"PLAT_FEISHU_LOGIN": "1", "PLAT_FEISHU_APP_ID": feishutest.AppID, "PLAT_FEISHU_APP_SECRET": rand.Text(),
		"PLAT_FEISHU_TENANT_KEY": feishutest.TenantKey, "PLAT_FEISHU_TENANT_ID": "7", "PLAT_PUBLIC_URL": feishutest.PublicURL,
	}
}

// lookup 把测试配置当作环境变量读取。
func lookup(env map[string]string) func(string) string {
	return func(name string) string { return env[name] }
}

// TestConfigReady 配置齐全时原样读出，结尾的斜杠不影响回调地址。
func TestConfigReady(t *testing.T) {
	env := fullEnv()
	env["PLAT_PUBLIC_URL"] += "/"
	cfg, bad := LoadConfig(lookup(env))
	require.Empty(t, bad)
	require.Equal(t, Config{AppID: feishutest.AppID, Secret: Secret(env["PLAT_FEISHU_APP_SECRET"]), TenantKey: feishutest.TenantKey,
		TenantID: 7, PublicURL: feishutest.PublicURL}, cfg)
}

// TestConfigSwitch 开关只认 1，其他写法都算关闭。
func TestConfigSwitch(t *testing.T) {
	for _, value := range []string{"", "0", "true", "on", " 1", "1 ", "11"} {
		env := fullEnv()
		env["PLAT_FEISHU_LOGIN"] = value
		cfg, bad := LoadConfig(lookup(env))
		require.Equal(t, []string{"PLAT_FEISHU_LOGIN"}, bad, value)
		require.Zero(t, cfg, value)
	}
}

// TestConfigMissing 缺任何一项都不开启，只报告变量名，不报告内容。
func TestConfigMissing(t *testing.T) {
	for name := range maps.Keys(fullEnv()) {
		if name == "PLAT_FEISHU_LOGIN" {
			continue
		}
		// 首尾空白多半是录入失误，按没有填处理。
		for _, value := range []string{"", " ", fullEnv()[name] + " "} {
			env := fullEnv()
			env[name] = value
			cfg, bad := LoadConfig(lookup(env))
			require.Equal(t, []string{name}, bad, "%s=%q", name, value)
			require.Zero(t, cfg)
		}
	}
}

// TestConfigTenantID 企业编号必须是正整数，零会让绑定落到平台默认企业。
func TestConfigTenantID(t *testing.T) {
	for _, value := range []string{"0", "-1", "a", "1.5", "4294967296"} {
		env := fullEnv()
		env["PLAT_FEISHU_TENANT_ID"] = value
		_, bad := LoadConfig(lookup(env))
		require.Equal(t, []string{"PLAT_FEISHU_TENANT_ID"}, bad, value)
	}
}

// TestConfigPublicURL 对外网址只能是站点根地址，并且必须加密传输，只有本机地址例外。
func TestConfigPublicURL(t *testing.T) {
	for _, value := range []string{"hr.example.com", "http://hr.example.com", "ftp://hr.example.com", "https://", "https://hr.example.com/app",
		"https://hr.example.com?a=1", "https://hr.example.com#a", "https://user@hr.example.com", "http://127.0.0.1.example.com", "https://hr.example.com//"} {
		env := fullEnv()
		env["PLAT_PUBLIC_URL"] = value
		_, bad := LoadConfig(lookup(env))
		require.Equal(t, []string{"PLAT_PUBLIC_URL"}, bad, value)
	}
	// 本机联调没有证书，允许回环地址。
	for _, value := range []string{"https://hr.example.com:8443", "http://127.0.0.1:5666", "http://localhost:5666"} {
		env := fullEnv()
		env["PLAT_PUBLIC_URL"] = value
		cfg, bad := LoadConfig(lookup(env))
		require.Empty(t, bad, value)
		require.Equal(t, value, cfg.PublicURL)
	}
}

// TestConfigNames 只读取约定的六个变量，没有可以改飞书接口地址的变量。
func TestConfigNames(t *testing.T) {
	env, names := fullEnv(), []string{}
	_, bad := LoadConfig(func(name string) string {
		names = append(names, name)
		return env[name]
	})
	require.Empty(t, bad)
	require.ElementsMatch(t, slices.Collect(maps.Keys(env)), names)
}

// TestSecretHidden 配置被任何格式打印时都不带出密钥。
func TestSecretHidden(t *testing.T) {
	cfg, _ := LoadConfig(lookup(fullEnv()))
	require.NotEmpty(t, string(cfg.Secret))
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		require.NotContains(t, fmt.Sprintf(format, cfg), string(cfg.Secret), format)
	}
	// 十六进制等写法同样不能还原。
	require.NotContains(t, fmt.Sprintf("%x", cfg.Secret), fmt.Sprintf("%x", string(cfg.Secret)))
}
