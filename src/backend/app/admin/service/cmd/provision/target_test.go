// 建库命令与服务共用同一连接规则，用本机假端口核对，不连接任何数据库。
package main

import (
	"bytes"
	"crypto/rand"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
)

// countDials 在本机空闲端口上只记录并关闭连接，返回地址和次数。
func countDials(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	var count atomic.Int32
	go func() {
		// 监听关闭后退出。
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			count.Add(1)
			_ = c.Close()
		}
	}()
	return l.Addr().String(), &count
}

// runDeployed 用正式的打开函数执行命令，核准摘要已经齐备。
func runDeployed(t *testing.T, mode string, data []byte) (string, error) {
	t.Helper()
	var out bytes.Buffer
	c := command{out: &out, env: os.Getenv, open: localdb.Open}
	// 先由复核命令得到摘要，该步不连接数据库。
	require.NoError(t, c.run(t.Context(), "review", bytes.NewReader(data)))
	t.Setenv("PLAT_PROVISION_APPROVED_DIGEST", strings.TrimSpace(out.String()))
	out.Reset()
	err := c.run(t.Context(), mode, bytes.NewReader(data))
	return out.String(), err
}

// TestCommandTarget 建库和开通只在登记完整时才连接部署库，失败时不透露连接信息。
func TestCommandTarget(t *testing.T) {
	data := testData(t)
	for _, mode := range []string{"prepare", "apply"} {
		t.Run(mode, func(t *testing.T) { checkTarget(t, mode, data) })
	}
}

// checkTarget 逐一改变登记值，核对命令是否碰到目标端口。
func checkTarget(t *testing.T, mode string, data []byte) {
	t.Helper()
	addr, count := countDials(t)
	secret := rand.Text()
	t.Setenv("PLAT_PASSWORD", rand.Text())
	t.Setenv("PLAT_DSN", "postgres://hrm_app:"+secret+"@"+addr+"/hrm_trial?sslmode=disable")
	// 没有登记、只登记一项或库名不同，都不能碰到目标。最后一组登记正确，才会发起连接。
	for _, v := range [][2]string{{"", ""}, {addr + "/hrm_trial", ""}, {"", "trial"}, {addr + "/hrm_other", "trial"}, {addr + "/hrm_trial", "trial"}} {
		require.Zero(t, count.Load())
		t.Setenv("PLAT_DB_TARGET", v[0])
		t.Setenv("PLAT_DB_MARK", v[1])
		// 假端口不是数据库，登记正确时也会失败，报错同样不能含连接信息。
		out, err := runDeployed(t, mode, data)
		require.ErrorIs(t, err, provision.ErrUnavailable)
		require.False(t, strings.Contains(out+err.Error(), secret) || strings.Contains(out+err.Error(), addr))
	}
	require.Positive(t, count.Load())
}
