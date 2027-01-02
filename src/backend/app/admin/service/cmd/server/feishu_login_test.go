// 启动装配：没有开启或缺项时不装配，日志只写变量名。
package main

import (
	"bytes"
	"crypto/rand"
	"log"
	"testing"

	"github.com/stretchr/testify/require"
)

// feishuEnv 一份齐全的合成配置。
func feishuEnv() map[string]string {
	return map[string]string{"PLAT_FEISHU_LOGIN": "1", "PLAT_FEISHU_APP_ID": "cli_example", "PLAT_FEISHU_APP_SECRET": rand.Text(),
		"PLAT_FEISHU_TENANT_KEY": "tenant-example-a", "PLAT_FEISHU_TENANT_ID": "7", "PLAT_PUBLIC_URL": "https://hr.example.com"}
}

// TestFeishuLoginWiring 只有开关打开并且六项齐全才装配，缺任何一项都留空，服务照常启动。
func TestFeishuLoginWiring(t *testing.T) {
	out, before := &bytes.Buffer{}, log.Writer()
	log.SetOutput(out)
	defer log.SetOutput(before)
	full := feishuEnv()
	require.NotNil(t, feishuLogin(nil, func(name string) string { return full[name] }))
	require.Empty(t, out.String())
	// 逐项拿掉，其余保持齐全。
	for missing := range full {
		got := feishuLogin(nil, func(name string) string {
			if name == missing {
				return ""
			}
			return full[name]
		})
		require.Nil(t, got, missing)
		// 缺哪项写哪项的变量名，不写任何配置内容。
		require.Contains(t, out.String(), missing)
		require.NotContains(t, out.String(), full["PLAT_FEISHU_APP_SECRET"])
		require.NotContains(t, out.String(), full["PLAT_FEISHU_TENANT_KEY"])
		out.Reset()
	}
}
