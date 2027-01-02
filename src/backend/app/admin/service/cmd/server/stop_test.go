// 停机顺序和时限。用停机信号走正式启动函数，只开本机空闲端口。
package main

import (
	"bytes"
	"context"
	"io"
	"log"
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

// freeAddress 取一个刚释放的本机端口，并关掉后台任务和本机识别。
func freeAddress(t *testing.T) string {
	t.Helper()
	// 空客户端不会被查询，所以不需要数据库。
	for _, name := range []string{"PLAT_BOOKS", "PLAT_WORKSPACE", "PLAT_DIRECTORY_ONLY", "PLAT_TRUSTED_PROXY", "PLAT_DIRECTORY_PORT", "PLAT_PER_KEYS_FILE"} {
		t.Setenv(name, "")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	t.Setenv("PLAT_LISTEN_ADDR", addr)
	return addr
}

// guardSignal 测试自己也接收停机信号，服务提前退出时不会误杀测试进程。
func guardSignal(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("该系统不支持向本进程发送停机信号")
	}
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(guard) })
}

// sendStop 向本进程发送容器停机时的同一种信号。
func sendStop(t *testing.T) {
	t.Helper()
	self, err := os.FindProcess(os.Getpid())
	require.NoError(t, err)
	require.NoError(t, self.Signal(syscall.SIGTERM))
}

// waitListening 等服务能应答后再继续。
func waitListening(t *testing.T, addr string) {
	t.Helper()
	require.Eventually(t, func() bool {
		out, err := http.Get("http://" + addr + "/admin/v1/me")
		if err != nil {
			return false
		}
		_ = out.Body.Close()
		return true
	}, 10*time.Second, 20*time.Millisecond)
}

// hangRequest 发出一个始终不传完正文的请求，返回断开函数。
func hangRequest(t *testing.T, addr string) func() {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	_, err = io.WriteString(c, "POST /admin/v1/login HTTP/1.1\r\nHost: local\r\nContent-Type: application/json\r\nContent-Length: 64\r\n\r\n{")
	require.NoError(t, err)
	// 留出时间让服务读到请求头并开始处理。
	time.Sleep(300 * time.Millisecond)
	return func() { _ = c.Close() }
}

// TestStopHungRequest 有请求一直不结束时，停机最多再等 12 秒，不会一直挂住。
func TestStopHungRequest(t *testing.T) {
	guardSignal(t)
	addr := freeAddress(t)
	done := make(chan error, 1)
	go func() { done <- serveHTTP(&localdb.Database{Client: ent.NewClient()}, "", directory.WorkspaceMode) }()
	waitListening(t, addr)
	release := hangRequest(t, addr)
	defer release()
	begin := time.Now()
	sendStop(t)
	// 提前返回说明没有等在办请求，超过时限说明会一直等下去。
	select {
	case err := <-done:
		require.NoError(t, err)
		require.GreaterOrEqual(t, time.Since(begin), 11*time.Second)
	case <-time.After(15 * time.Second):
		release()
		<-done
		t.Fatal("有请求没结束时停机没有时限")
	}
}

// stopServer 启动一次服务并发停机信号，用给定的等待函数代替真实任务，返回启动函数的结果。
func stopServer(t *testing.T, wait func(context.Context) error) error {
	t.Helper()
	guardSignal(t)
	addr := freeAddress(t)
	bundle, err := wireServer(ent.NewClient(), "", directory.WorkspaceMode)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- runServer(bundle, wait) }()
	waitListening(t, addr)
	sendStop(t)
	// 没有在办请求时应很快退出，10 秒只用来防止卡死。
	select {
	case err = <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("服务没有按停机信号退出")
		return nil
	}
}

// TestStopOrder 端口先关闭，再等在办任务，等待时限为 10 秒。
func TestStopOrder(t *testing.T) {
	calls := 0
	err := stopServer(t, func(ctx context.Context) error {
		calls++
		// 仍能连上说明还会接到新任务。
		_, dial := net.DialTimeout("tcp", os.Getenv("PLAT_LISTEN_ADDR"), time.Second)
		require.Error(t, dial)
		until, ok := ctx.Deadline()
		require.True(t, ok)
		require.InDelta(t, 10, time.Until(until).Seconds(), 1)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 1, calls)
}

// TestStopUnfinished 没等到任务办完时只写固定代号，不算启动失败，不写错误原文。
func TestStopUnfinished(t *testing.T) {
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(old)
	require.NoError(t, stopServer(t, func(context.Context) error { return context.DeadlineExceeded }))
	require.Contains(t, out.String(), "PLAT_STOP_JOBS_PENDING")
	require.NotContains(t, out.String(), context.DeadlineExceeded.Error())
}
