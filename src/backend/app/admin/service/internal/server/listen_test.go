// 监听地址只测解析规则和装配接线，不连接数据库。
package server

import (
	"net"
	"strings"
	"testing"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/service"
)

// listenProxy 合成的代理网段，为文档保留地址。
const listenProxy = "192.0.2.10/32"

// listenEnv 用固定键值代替进程环境，未列出的变量视为未设置。
func listenEnv(pairs ...string) func(string) string {
	values := make(map[string]string, len(pairs)/2)
	// 参数按名称、取值成对给出。
	for i := 0; i+1 < len(pairs); i += 2 {
		values[pairs[i]] = pairs[i+1]
	}
	return func(name string) string { return values[name] }
}

// TestListenDefault 什么都不设时，两种模式都只监听本机原端口。
func TestListenDefault(t *testing.T) {
	for _, directory := range []bool{true, false} {
		addr, err := listenAddress(listenEnv(), directory)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1:7788", addr)
	}
}

// TestListenDirectoryPort 旧变量只改端口，写错时仍是原端口，旧模式不读取。
func TestListenDirectoryPort(t *testing.T) {
	addr, err := listenAddress(listenEnv("PLAT_DIRECTORY_PORT", "7820"), true)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:7820", addr)
	// 无效端口沿用原来的静默回退，不能变成启动失败。
	for _, port := range []string{"abc", "0", "-1", "70000", " 7820"} {
		addr, err = listenAddress(listenEnv("PLAT_DIRECTORY_PORT", port), true)
		require.NoError(t, err, port)
		require.Equal(t, "127.0.0.1:7788", addr, port)
	}
	addr, err = listenAddress(listenEnv("PLAT_DIRECTORY_PORT", "7820"), false)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:7788", addr)
}

// TestListenPublic 对本机以外监听必须先说明信任哪个代理，只有空格等于没有设置。
func TestListenPublic(t *testing.T) {
	for _, raw := range []string{"0.0.0.0:7788", "[::]:7788", "192.0.2.5:7788"} {
		addr, err := listenAddress(listenEnv("PLAT_LISTEN_ADDR", raw, "PLAT_TRUSTED_PROXY", listenProxy), true)
		require.NoError(t, err, raw)
		require.Equal(t, raw, addr)
		// 代理变量缺失或只有空格时，来源限制不会生效，不能对外监听。
		for _, proxy := range []string{"", "  "} {
			_, err = listenAddress(listenEnv("PLAT_LISTEN_ADDR", raw, "PLAT_TRUSTED_PROXY", proxy), true)
			require.ErrorIs(t, err, errListen, raw)
		}
	}
}

// TestListenLoopback 本机地址不要求代理，并优先于旧端口变量。
func TestListenLoopback(t *testing.T) {
	for _, raw := range []string{"127.0.0.1:9000", "[::1]:9000"} {
		addr, err := listenAddress(listenEnv("PLAT_LISTEN_ADDR", raw, "PLAT_DIRECTORY_PORT", "7820"), true)
		require.NoError(t, err, raw)
		require.Equal(t, raw, addr)
	}
}

// TestListenReject 只收完整的地址和端口，其余写法一律启动失败，报错不带原值。
func TestListenReject(t *testing.T) {
	for _, raw := range []string{"localhost:7788", "hr.example.com:7788", ":7788", "7788", "127.0.0.1", "127.0.0.1:0",
		"127.0.0.1:70000", "[fe80::1%en0]:7788", " 127.0.0.1:7788", "127.0.0.1:7788 ", "  ", "http://127.0.0.1:7788"} {
		_, err := listenAddress(listenEnv("PLAT_LISTEN_ADDR", raw, "PLAT_TRUSTED_PROXY", listenProxy), true)
		require.ErrorIs(t, err, errListen, raw)
		// 报错只说明变量名，不回显填写的内容。
		require.False(t, strings.TrimSpace(raw) != "" && strings.Contains(err.Error(), strings.TrimSpace(raw)), raw)
	}
}

// TestListenLegacyMode 旧模式没有账套隔离，设置了新变量就拒绝启动。
func TestListenLegacyMode(t *testing.T) {
	_, err := listenAddress(listenEnv("PLAT_LISTEN_ADDR", "127.0.0.1:9000"), false)
	require.ErrorIs(t, err, errListen)
}

// listenPlatform 只构造服务对象，数据库客户端没有驱动，任何查询都会失败。
func listenPlatform(mode directory.Mode) (*service.Platform, *ent.Client) {
	db := ent.NewClient()
	auth := identity.New(db, "")
	return service.NewPlatform(auth, nil, nil, service.Management{Directory: directory.NewWithMode(db, auth, mode)}), db
}

// freeAddress 取得一个当前空闲的本机地址。
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, l.Close()) }()
	return l.Addr().String()
}

// boundAddress 返回服务实际占用的地址，随后立即释放端口。
func boundAddress(t *testing.T, s *khttp.Server) string {
	t.Helper()
	at, err := s.Endpoint()
	require.NoError(t, err)
	// 先停止再启动会直接返回并关闭监听，不处理任何请求。
	require.NoError(t, s.Stop(t.Context()))
	require.NoError(t, s.Start(t.Context()))
	return at.Host
}

// TestListenHTTPLegacyPort 测试专用入口保持只认旧端口变量。
func TestListenHTTPLegacyPort(t *testing.T) {
	addr := freeAddress(t)
	_, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	t.Setenv("PLAT_DIRECTORY_PORT", port)
	t.Setenv("PLAT_LISTEN_ADDR", "")
	svc, _ := listenPlatform(directory.WorkspaceMode)
	require.Equal(t, addr, boundAddress(t, NewHTTP(svc)))
}

// TestListenPersonnelServer 正式启动入口采用新变量，无效时在装配前返回错误。
func TestListenPersonnelServer(t *testing.T) {
	_, port, err := net.SplitHostPort(freeAddress(t))
	require.NoError(t, err)
	t.Setenv("PLAT_DIRECTORY_PORT", port)
	addr := freeAddress(t)
	t.Setenv("PLAT_LISTEN_ADDR", addr)
	t.Setenv("PLAT_TRUSTED_PROXY", "")
	svc, db := listenPlatform(directory.BooksMode)
	srv, err := PersonnelServer(svc, db, &data.PersonnelKeys{}, PersonnelMaterials())
	require.NoError(t, err)
	require.Equal(t, addr, boundAddress(t, srv))
	// 对外监听没有说明代理时拒绝，且不改动传入的服务。
	t.Setenv("PLAT_LISTEN_ADDR", "0.0.0.0:7788")
	svc, db = listenPlatform(directory.BooksMode)
	_, err = PersonnelServer(svc, db, &data.PersonnelKeys{}, PersonnelMaterials())
	require.ErrorIs(t, err, errListen)
	require.Nil(t, svc.Database)
}
