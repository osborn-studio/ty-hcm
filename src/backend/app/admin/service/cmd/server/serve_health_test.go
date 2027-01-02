// 用正式的启动函数核对监听地址和健康检查接线，只开本机空闲端口。
package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// serveTest 保存一次正式启动的访问地址。
type serveTest struct {
	t    *testing.T // 当前测试
	base string     // 服务根地址
}

// startServe 在空闲端口上启动正式服务，测试结束时按停机信号退出并等待返回。
func startServe(t *testing.T, db *localdb.Database) serveTest {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("该系统不支持向本进程发送停机信号")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	t.Setenv("PLAT_LISTEN_ADDR", addr)
	// 后台任务资格和本机识别都关闭，空客户端不会被查询。
	for _, name := range []string{"PLAT_BOOKS", "PLAT_WORKSPACE", "PLAT_TRUSTED_PROXY", "PLAT_DIRECTORY_PORT", "PLAT_PER_KEYS_FILE"} {
		t.Setenv(name, "")
	}
	done := make(chan error, 1)
	go func() { done <- serveHTTP(db, "", directory.WorkspaceMode) }()
	stopServe(t, done)
	s := serveTest{t: t, base: "http://" + addr}
	require.Eventually(t, func() bool { return s.status("/healthz") == http.StatusOK }, 10*time.Second, 20*time.Millisecond)
	return s
}

// stopServe 登记停机步骤。测试自己也接收信号，服务提前退出时不会误杀测试进程。
func stopServe(t *testing.T, done <-chan error) {
	t.Helper()
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGTERM)
	t.Cleanup(func() {
		defer signal.Stop(guard)
		self, err := os.FindProcess(os.Getpid())
		require.NoError(t, err)
		require.NoError(t, self.Signal(syscall.SIGTERM))
		// 停机信号应让启动函数正常返回。
		select {
		case err = <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Error("服务没有按停机信号退出")
		}
	})
}

// fetch 不带令牌读取一个路径，连接失败时状态为零。
func (s serveTest) fetch(path string) (int, string) {
	out, err := http.Get(s.base + path)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = out.Body.Close() }()
	body, err := io.ReadAll(out.Body)
	require.NoError(s.t, err)
	return out.StatusCode, string(body)
}

// status 只取状态码。
func (s serveTest) status(path string) int {
	code, _ := s.fetch(path)
	return code
}

// TestServeHealthDown 没有可用数据库时进程存活、就绪失败，业务接口仍要登录。
func TestServeHealthDown(t *testing.T) {
	s := startServe(t, &localdb.Database{Client: ent.NewClient()})
	code, body := s.fetch("/readyz")
	require.Equal(t, http.StatusServiceUnavailable, code)
	require.Equal(t, "unavailable", body)
	require.Equal(t, http.StatusUnauthorized, s.status("/admin/v1/me"))
}

// TestDatabaseServeHealth 连接本机测试库时就绪成功，数据库关闭后变为失败。
func TestDatabaseServeHealth(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	// 没有测试库时跳过，不能用开发库代替。
	if raw == "" {
		t.Skip("需要本机 plat_test")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	require.NoError(t, err)
	// 中途失败时也回收本次模式，重复关闭没有影响。
	t.Cleanup(db.Close)
	s := startServe(t, db)
	code, body := s.fetch("/readyz")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "ok", body)
	db.Close()
	require.Equal(t, http.StatusServiceUnavailable, s.status("/readyz"))
	require.Equal(t, http.StatusOK, s.status("/healthz"))
}
