// 用真实连接核对收请求的时限：慢连接会断开并说明原因，正常的慢上传、长时间的导入和下载不受影响。
package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/startstage"
)

const (
	uploadPath  = materialRoute                       // 上传入职照片
	previewPath = perHTTPPrefix + "approvals/preview" // 审批预览，退补时可能带证件照片
	plainPath   = "/admin/v1/login"                   // 普通请求
	agentPath   = "/agent/v1/login/start"             // AI 接入发起登录
)

// quickLimits 测试里把时限缩短，不用等几分钟。
var quickLimits = readLimits{header: 400 * time.Millisecond, body: 700 * time.Millisecond}

// uploadRPC 只接上传这一个接口，记下办理了几次。
type uploadRPC struct {
	admin.EnterprisePersonnelHTTPServer               // 生成接口的其余入口
	calls                               *atomic.Int32 // 进入办理的次数
	wait                                time.Duration // 收完以后还要办多久
}

// UploadPersonnelMaterial 按设定的时间办理，途中被取消就返回取消原因。
func (u uploadRPC) UploadPersonnelMaterial(ctx context.Context, _ *api.PersonnelUploadRequest) (*api.PersonnelDraftReply, error) {
	u.calls.Add(1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(u.wait):
		return &api.PersonnelDraftReply{}, ctx.Err()
	}
}

// slowDownload 分几次写完一份内容，总时间比收请求的时限长。
func slowDownload(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow-download" {
			next.ServeHTTP(w, r)
			return
		}
		// 每次写完都立即发出，中间停顿。
		for range 6 {
			_, _ = io.WriteString(w, "part;")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(quickLimits.body / 3)
		}
		if r.Context().Err() == nil {
			_, _ = io.WriteString(w, "end")
		}
	})
}

// readSite 在本机空闲端口启动真实装配，返回地址。
func readSite(t *testing.T, limits readLimits, rpc uploadRPC) string {
	t.Helper()
	svc := &service.Platform{Agent: agenttoken.New(nil, nil, agenttoken.Setup{Open: true, Installed: true})}
	s := newHTTP(svc, site{addr: "127.0.0.1:0", limits: limits}, slowDownload)
	admin.RegisterEnterprisePersonnelHTTPServer(s, rpc)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return l.Addr().String()
}

// dialSite 连上服务。整个用例最多等 30 秒，服务不断开时也能结束。
func dialSite(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	require.NoError(t, c.SetDeadline(time.Now().Add(30*time.Second)))
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// head 一个请求的请求头，正文长度按填写的值声明。
func head(path string, size int) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: local\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n", path, size)
}

// closedSoon 服务在两秒内断开连接才算释放。
func closedSoon(t *testing.T, c net.Conn, r *bufio.Reader) {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := r.ReadByte()
	// 读到结尾或被重置都说明已经断开，只有测试自己等到时限才是没有释放。
	require.Error(t, err)
	require.NotErrorIs(t, err, os.ErrDeadlineExceeded, "连接还占着")
}

// TestReadLimitHeader 请求头一直不发完，或者连上以后什么都不发，到时都断开。
func TestReadLimitHeader(t *testing.T) {
	addr := readSite(t, quickLimits, uploadRPC{calls: new(atomic.Int32)})
	for _, sent := range []string{"", "POST " + uploadPath + " HTTP/1.1\r\nHost: local\r\nX-Slow: "} {
		c := dialSite(t, addr)
		_, err := io.WriteString(c, sent)
		require.NoError(t, err)
		closedSoon(t, c, bufio.NewReader(c))
	}
}

// TestReadLimitBody 正文一点一点发、一直发不完时，四类入口都返回 408 和原因并断开，不进入办理。
func TestReadLimitBody(t *testing.T) {
	calls := new(atomic.Int32)
	addr := readSite(t, quickLimits, uploadRPC{calls: calls})
	for _, path := range []string{uploadPath, previewPath, plainPath, agentPath} {
		t.Run(path, func(t *testing.T) {
			c := dialSite(t, addr)
			_, err := io.WriteString(c, head(path, 200000)+`{"content":"`)
			require.NoError(t, err)
			defer trickle(c)()
			// 先读到完整的原因，再确认连接已经断开。
			in := bufio.NewReader(c)
			out, raw := answer(t, in)
			require.Equal(t, http.StatusRequestTimeout, out.StatusCode, raw)
			require.True(t, out.Close, "没有说明要断开连接")
			requireSlowReason(t, path, raw)
			closedSoon(t, c, in)
		})
	}
	require.Zero(t, calls.Load(), "没有收完就开始办理")
}

// answer 读出一份完整的应答，连接留给后面继续核对。
func answer(t *testing.T, in *bufio.Reader) (*http.Response, string) {
	t.Helper()
	out, err := http.ReadResponse(in, nil)
	require.NoError(t, err)
	raw, err := io.ReadAll(out.Body)
	require.NoError(t, err)
	return out, string(raw)
}

// trickle 每 50 毫秒发一个字符，连接断开或调用停止时结束。
func trickle(c net.Conn) func() {
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		for ctx.Err() == nil {
			if _, err := io.WriteString(c, "A"); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	return stop
}

// requireSlowReason 网页和 AI 接口各用自己的错误格式，都要说清楚是没收完。
func requireSlowReason(t *testing.T, path, raw string) {
	t.Helper()
	var web struct {
		Code            int
		Reason, Message string
		Error           struct{ Code, Message string }
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &web), raw)
	// 两种格式的说明放在不同位置。
	if path == agentPath {
		require.Equal(t, "VALIDATION", web.Error.Code)
		require.Contains(t, web.Error.Message, "没有收完")
		return
	}
	require.Equal(t, 408, web.Code)
	require.Equal(t, "REQUEST_TIMEOUT", web.Reason)
	require.Contains(t, web.Message, "没有收完")
}

// TestReadLimitPhone 手机网络慢、上传超过 10 秒时照常办理，不会一收完就说超时。同一连接还能接着用。
func TestReadLimitPhone(t *testing.T) {
	calls := new(atomic.Int32)
	addr := readSite(t, readLimits{header: 5 * time.Second, body: 25 * time.Second}, uploadRPC{calls: calls})
	c := dialSite(t, addr)
	body := `{"fileName":"photo.jpg","content":"` + base64.StdEncoding.EncodeToString(make([]byte, 300<<10)) + `"}`
	_, err := io.WriteString(c, head(uploadPath, len(body)))
	require.NoError(t, err)
	sendSlowly(t, c, body)
	in := bufio.NewReader(c)
	// 第一次是照片的答复，第二次是同一连接上的下一个请求。
	for n := range 2 {
		out, raw := answer(t, in)
		require.Equal(t, 200, out.StatusCode, raw)
		require.EqualValues(t, n+1, calls.Load())
		_, err = io.WriteString(c, head(uploadPath, 2)+"{}")
		require.NoError(t, err)
	}
}

// sendSlowly 分 12 次、每秒一次发完，总共超过 10 秒。
func sendSlowly(t *testing.T, c net.Conn, body string) {
	t.Helper()
	size := len(body)/12 + 1
	for at := 0; at < len(body); at += size {
		time.Sleep(time.Second)
		_, err := io.WriteString(c, body[at:min(at+size, len(body))])
		require.NoError(t, err)
	}
}

// TestReadLimitLongJob 收完以后办得久、下载得久，都不受收请求的时限影响。
func TestReadLimitLongJob(t *testing.T) {
	calls := new(atomic.Int32)
	addr := readSite(t, quickLimits, uploadRPC{calls: calls, wait: 3 * quickLimits.body})
	out, err := http.Post("http://"+addr+uploadPath, "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	raw, err := io.ReadAll(out.Body)
	require.NoError(t, err)
	require.NoError(t, out.Body.Close())
	require.Equal(t, 200, out.StatusCode, string(raw))
	// 下载用的是带正文的请求，和导出接口一样。
	out, err = http.Post("http://"+addr+"/slow-download", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	raw, err = io.ReadAll(out.Body)
	require.NoError(t, err)
	require.NoError(t, out.Body.Close())
	require.Equal(t, strings.Repeat("part;", 6)+"end", string(raw))
}

// TestReadLimitTooLarge 先收正文以后，超过大小和中途断开的答复与原来相同，不会误报成太慢。
func TestReadLimitTooLarge(t *testing.T) {
	calls := new(atomic.Int32)
	addr := readSite(t, defaultLimits(), uploadRPC{calls: calls})
	for path, want := range map[string]int{plainPath: 400, previewPath: 413} {
		out, err := http.Post("http://"+addr+path, "application/json", strings.NewReader(`{"x":"`+strings.Repeat("a", 200000)+`"}`))
		require.NoError(t, err)
		require.Equal(t, want, out.StatusCode, path)
		require.NoError(t, out.Body.Close())
	}
	// 只发一半就关掉发送方向，按正文不完整答复。
	c := dialSite(t, addr)
	_, err := io.WriteString(c, head(uploadPath, 200)+`{"content":"`)
	require.NoError(t, err)
	require.NoError(t, c.(*net.TCPConn).CloseWrite())
	out, err := http.ReadResponse(bufio.NewReader(c), nil)
	require.NoError(t, err)
	require.Equal(t, 400, out.StatusCode)
	require.Zero(t, calls.Load())
}

// TestReadLimitConfig 不设用默认值，两端可以取，写错和关掉都拒绝，报错不带原值。
func TestReadLimitConfig(t *testing.T) {
	const header, body = "PLAT_READ_HEADER_TIMEOUT", "PLAT_READ_BODY_TIMEOUT"
	got, err := readTimeouts(listenEnv())
	require.NoError(t, err)
	require.Equal(t, readLimits{header: 10 * time.Second, body: 5 * time.Minute}, got)
	for _, one := range []readLimits{{time.Second, 30 * time.Second}, {time.Minute, 30 * time.Minute}} {
		got, err = readTimeouts(listenEnv(header, one.header.String(), body, one.body.String()))
		require.NoError(t, err)
		require.Equal(t, one, got)
	}
	// 两项共用的错误写法，再加各自超出范围的值。
	bad := map[string][]string{header: {"999ms", "61s", "5m"}, body: {"29s", "31m", "1h"}}
	for name, extra := range bad {
		for _, raw := range append(extra, "0", "0s", "-10s", "10", "abc", " 30s", "30s ", "  ") {
			_, err = readTimeouts(listenEnv(name, raw))
			require.ErrorIs(t, err, errReadLimits, raw)
			require.Equal(t, errReadLimits.Error(), err.Error(), "报错带出了填写的内容")
		}
	}
}

// TestReadLimitRoom 默认时限留给手机的余量：最大的照片每秒不到 100 KB，10 MB 的照片每秒不到 50 KB 就能传完。
func TestReadLimitRoom(t *testing.T) {
	seconds := int(defaultLimits().body / time.Second)
	require.Less(t, (base64.StdEncoding.EncodedLen(per.MaterialLimit)+4096)/seconds, 100_000)
	require.Less(t, base64.StdEncoding.EncodedLen(10<<20)/seconds, 50_000)
	// 普通请求再慢也不用等这么久。
	require.Less(t, plainWait, defaultLimits().body)
}

// TestReadLimitServer 正式启动装上配置的时限，写错时带固定代号拒绝启动，且不改动传入的服务。
func TestReadLimitServer(t *testing.T) {
	t.Setenv("PLAT_LISTEN_ADDR", "")
	t.Setenv("PLAT_READ_HEADER_TIMEOUT", "7s")
	svc, db := listenPlatform(directory.BooksMode)
	srv, err := PersonnelServer(svc, db, &data.PersonnelKeys{}, PersonnelMaterials())
	require.NoError(t, err)
	require.Equal(t, 7*time.Second, srv.ReadHeaderTimeout)
	require.Equal(t, 3*time.Minute, srv.IdleTimeout)
	// 总读取时限和写出时限不能设，否则会打断导入和导出。
	require.Zero(t, srv.ReadTimeout)
	require.Zero(t, srv.WriteTimeout)
	t.Setenv("PLAT_READ_BODY_TIMEOUT", "0")
	svc, db = listenPlatform(directory.BooksMode)
	_, err = PersonnelServer(svc, db, &data.PersonnelKeys{}, PersonnelMaterials())
	require.ErrorIs(t, err, errReadLimits)
	require.Equal(t, startstage.Config, startstage.Of(err))
	require.Nil(t, svc.Database)
}
