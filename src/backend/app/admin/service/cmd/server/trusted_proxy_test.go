// 代理网段写错时必须在连接业务之前拒绝启动。
package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestTrustedProxies 未设置时不信任任何代理，设置后只接受明确的网段。
func TestTrustedProxies(t *testing.T) {
	t.Setenv("PLAT_TRUSTED_PROXY", "")
	out, err := trustedProxies()
	require.NoError(t, err)
	require.Empty(t, out)
	t.Setenv("PLAT_TRUSTED_PROXY", "192.0.2.1/32, 192.0.2.2/32")
	out, err = trustedProxies()
	require.NoError(t, err)
	require.Len(t, out, 2)
}

// TestTrustedProxiesReject 放开全部地址时启动失败，不会退回为默认值继续运行。
func TestTrustedProxiesReject(t *testing.T) {
	for _, raw := range []string{"0.0.0.0/0", "::/0", "gateway"} {
		t.Setenv("PLAT_TRUSTED_PROXY", raw)
		// 空数据库句柄只有在提前拒绝时才不会被使用。
		require.Error(t, serveHTTP(&localdb.Database{}, "", directory.LegacyMode), raw)
	}
}
