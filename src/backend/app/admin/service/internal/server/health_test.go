// 健康检查用假的就绪函数核对，不连接数据库，等待时间由虚拟时钟推进。
package server

import (
	"bytes"
	"context"
	"errors"
	"log"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
)

// healthServer 只装配原有限流过滤器和健康检查。
func healthServer(ready func(context.Context) error) *khttp.Server {
	s := khttp.NewServer(khttp.Filter(limit))
	RegisterHealth(s, ready)
	return s
}

// readyOK 表示数据库可用。
func readyOK(context.Context) error { return nil }

// probeHealth 发送一次不带令牌的请求。
func probeHealth(h stdhttp.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

// captureLog 暂时接管标准日志，测试结束后还原。
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &out
}

// TestHealthReady 数据库正常时两个检查都成功，正文只有固定文字，不允许缓存。
func TestHealthReady(t *testing.T) {
	s := healthServer(readyOK)
	for _, path := range []string{"/healthz", "/readyz"} {
		for _, method := range []string{stdhttp.MethodGet, stdhttp.MethodHead} {
			w := probeHealth(s, method, path)
			require.Equal(t, stdhttp.StatusOK, w.Code, path)
			require.Equal(t, "ok", w.Body.String())
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		}
	}
}

// TestHealthDown 数据库断开时进程仍算存活，就绪失败，应答和日志都没有错误原文。
func TestHealthDown(t *testing.T) {
	out := captureLog(t)
	s := healthServer(func(context.Context) error {
		return errors.New("postgres://hrm_app:synthetic@db:5432/hrm_trial")
	})
	require.Equal(t, stdhttp.StatusOK, probeHealth(s, stdhttp.MethodGet, "/healthz").Code)
	w := probeHealth(s, stdhttp.MethodGet, "/readyz")
	require.Equal(t, stdhttp.StatusServiceUnavailable, w.Code)
	require.Equal(t, "unavailable", w.Body.String())
	// 日志只有固定代号和错误类型。
	require.Contains(t, out.String(), "PLAT_NOT_READY *errors.errorString")
	require.NotContains(t, out.String(), "synthetic")
	require.NotContains(t, out.String(), "hrm_trial")
}

// TestHealthFailureLog 连续失败只记一次，恢复后再失败才重新记录。
func TestHealthFailureLog(t *testing.T) {
	out := captureLog(t)
	var failing atomic.Bool
	s := healthServer(func(context.Context) error {
		if failing.Load() {
			return errors.New("断开")
		}
		return nil
	})
	// 两段故障之间隔着一次恢复。
	for _, state := range []bool{true, true, true, false, true, true} {
		failing.Store(state)
		probeHealth(s, stdhttp.MethodGet, "/readyz")
	}
	require.Equal(t, 2, strings.Count(out.String(), "PLAT_NOT_READY"))
}

// probeTogether 同时发出三次就绪探测，全部应答失败后返回所用时间。
func probeTogether(t *testing.T, s *khttp.Server) time.Duration {
	t.Helper()
	began := time.Now()
	var done sync.WaitGroup
	for range 3 {
		done.Go(func() {
			assert.Equal(t, stdhttp.StatusServiceUnavailable, probeHealth(s, stdhttp.MethodGet, "/readyz").Code)
		})
	}
	done.Wait()
	return time.Since(began)
}

// TestHealthSlow 检查函数不理会取消时，两秒后仍会应答，同时到达的探测不会重复占用连接。
func TestHealthSlow(t *testing.T) {
	captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		s := healthServer(func(context.Context) error {
			calls.Add(1)
			<-release
			return nil
		})
		// 三次探测同时到达，只有一次真正检查数据库。
		require.Equal(t, 2*time.Second, probeTogether(t, s))
		require.EqualValues(t, 1, calls.Load())
		// 卡住的检查结束后恢复正常。
		close(release)
		synctest.Wait()
		require.Equal(t, stdhttp.StatusOK, probeHealth(s, stdhttp.MethodGet, "/readyz").Code)
	})
}

// TestHealthDeadline 检查函数能收到两秒时限，探测方提前断开不算数据库故障。
func TestHealthDeadline(t *testing.T) {
	out := captureLog(t)
	s := healthServer(func(ctx context.Context) error {
		at, ok := ctx.Deadline()
		if !ok || time.Until(at) > 2*time.Second {
			return errors.New("没有时限")
		}
		return ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequestWithContext(ctx, stdhttp.MethodGet, "/readyz", nil))
	require.Equal(t, stdhttp.StatusOK, w.Code)
	require.Empty(t, out.String())
}

// TestHealthMethods 只接受读取，其他方法不触发数据库检查。
func TestHealthMethods(t *testing.T) {
	s := healthServer(func(context.Context) error {
		t.Error("不应检查数据库")
		return nil
	})
	for _, path := range []string{"/healthz", "/readyz"} {
		for _, method := range []string{stdhttp.MethodPost, stdhttp.MethodPut, stdhttp.MethodDelete} {
			w := probeHealth(s, method, path)
			require.Equal(t, stdhttp.StatusMethodNotAllowed, w.Code, path)
			require.Equal(t, "GET, HEAD", w.Header().Get("Allow"))
		}
	}
}

// TestHealthAccessLog 两个检查不写访问日志，其他路径照旧每次一行。
func TestHealthAccessLog(t *testing.T) {
	out := captureLog(t)
	s := healthServer(readyOK)
	probeHealth(s, stdhttp.MethodGet, "/healthz")
	probeHealth(s, stdhttp.MethodGet, "/readyz")
	require.Empty(t, out.String())
	// 相近路径不能借此躲过日志。
	for _, path := range []string{"/admin/v1/me", "/healthz/x", "/readyz2"} {
		out.Reset()
		probeHealth(s, stdhttp.MethodGet, path)
		require.Contains(t, out.String(), "PLAT GET bytes=0", path)
	}
}

// TestHealthAuth 各运行模式下检查都不要令牌，业务接口仍要登录。
func TestHealthAuth(t *testing.T) {
	captureLog(t)
	for _, mode := range []directory.Mode{directory.LegacyMode, directory.DirectoryMode, directory.WorkspaceMode, directory.BooksMode} {
		svc, _ := listenPlatform(mode)
		s := NewHTTP(svc)
		RegisterHealth(s, readyOK)
		require.Equal(t, stdhttp.StatusOK, probeHealth(s, stdhttp.MethodGet, "/healthz").Code)
		require.Equal(t, stdhttp.StatusOK, probeHealth(s, stdhttp.MethodGet, "/readyz").Code)
		require.Equal(t, stdhttp.StatusUnauthorized, probeHealth(s, stdhttp.MethodGet, "/admin/v1/me").Code)
	}
}
