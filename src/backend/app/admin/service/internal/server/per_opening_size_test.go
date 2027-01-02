// 在职名单整本发送的大小和排队：只有检查和提交放宽，超出说明原因，大文件一次只办一份。
package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/service"
)

// openingPrefix 在职名单各接口共用的前缀。
const openingPrefix = "/admin/v1/enterprise-personnel-opening/"

// openingRPC 只记下收到的文件大小，可以停在办理中。
type openingRPC struct {
	admin.PersonnelOpeningHTTPServer               // 生成接口的其余入口
	size                             *atomic.Int64 // 最近一次收到的文件字节数
	entered                          chan struct{} // 每进入一次放一个
	hold                             chan struct{} // 关闭以后才办完，空值表示不停
}

// receive 记下文件大小，需要时停住。
func (o openingRPC) receive(in *api.OpeningRequest) (*api.OpeningReply, error) {
	o.size.Store(int64(len(in.Content)))
	o.entered <- struct{}{}
	if o.hold != nil {
		<-o.hold
	}
	return &api.OpeningReply{State: "ELIGIBLE"}, nil
}

// PreviewOpening 检查名单。
func (o openingRPC) PreviewOpening(_ context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return o.receive(in)
}

// SubmitOpening 提交名单里的一个人。
func (o openingRPC) SubmitOpening(_ context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return o.receive(in)
}

// ReviewOpening 核对不带文件。
func (o openingRPC) ReviewOpening(_ context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return o.receive(in)
}

// openingSite 真实装配，只把名单接口换成替身。
func openingSite(rpc openingRPC) *khttp.Server {
	s := newHTTP(&service.Platform{}, site{addr: "127.0.0.1:0", limits: defaultLimits()})
	admin.RegisterPersonnelOpeningHTTPServer(s, rpc)
	return s
}

// openingServe 在本机空闲端口启动，返回名单接口的地址前缀。
func openingServe(t *testing.T, rpc openingRPC) string {
	t.Helper()
	s := openingSite(rpc)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return "http://" + l.Addr().String() + openingPrefix
}

// openingBook 一份指定大小的名单请求。
func openingBook(t *testing.T, size int) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"objectId": "a", "content": make([]byte, size)})
	require.NoError(t, err)
	return string(raw)
}

// openingPost 发一次请求，返回状态和答复。
func openingPost(t *testing.T, url string, body io.Reader) (int, map[string]any) {
	t.Helper()
	out, err := http.Post(url, "application/json", body)
	require.NoError(t, err)
	defer func() { require.NoError(t, out.Body.Close()) }()
	got := map[string]any{}
	require.NoError(t, json.NewDecoder(out.Body).Decode(&got))
	return out.StatusCode, got
}

// TestOpeningSizeLimit 检查和提交能收下需求写的最大文件，核对和带查询串的地址仍按普通上限。
func TestOpeningSizeLimit(t *testing.T) {
	rpc := openingRPC{size: new(atomic.Int64), entered: make(chan struct{}, 9)}
	url := openingServe(t, rpc)
	for _, step := range []string{"preview", "submit"} {
		code, _ := openingPost(t, url+step, strings.NewReader(openingBook(t, perfile.MaxFile)))
		require.Equal(t, 200, code, step)
		require.EqualValues(t, perfile.MaxFile, rpc.size.Load(), step)
	}
	// 不带文件的动作用不着放宽。
	for _, step := range []string{"review", "preview?a=1", "submit?a=1"} {
		code, _ := openingPost(t, url+step, strings.NewReader(openingBook(t, 100_000)))
		require.Equal(t, 400, code, step)
	}
	require.Len(t, rpc.entered, 2)
}

// TestOpeningSizeRefused 超出上限答复 413 和固定原因，不管请求有没有先说明长度，都不进入办理。
func TestOpeningSizeRefused(t *testing.T) {
	rpc := openingRPC{size: new(atomic.Int64), entered: make(chan struct{}, 9)}
	s := openingSite(rpc)
	book := openingBook(t, perfile.MaxFile+8192)
	for _, step := range []string{"preview", "submit"} {
		// 包一层以后不知道长度，等于分段发送。
		for name, body := range map[string]io.Reader{"有长度": strings.NewReader(book), "没有长度": io.MultiReader(strings.NewReader(book))} {
			w, q := httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, openingPrefix+step, body)
			q.Header.Set("Content-Type", "application/json")
			s.ServeHTTP(w, q)
			require.Equal(t, 413, w.Code, step+name)
			require.Contains(t, w.Body.String(), "PER_FILE_TOO_LARGE", step+name)
		}
	}
	require.Empty(t, rpc.entered)
}

// arrived 等一个请求进入办理，被提前拒绝时不会一直等。
func (o openingRPC) arrived(t *testing.T) {
	t.Helper()
	select {
	case <-o.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("请求没有进入办理")
	}
}

// TestOpeningSizeQueue 大文件一次只办一份，后来的等前一份办完。等得太久答复请求较多，小请求不用排队。
func TestOpeningSizeQueue(t *testing.T) {
	old := openingFiles
	t.Cleanup(func() { openingFiles = old })
	openingFiles = newFileGate(1, 300*time.Millisecond)
	rpc := openingRPC{size: new(atomic.Int64), entered: make(chan struct{}, 9), hold: make(chan struct{})}
	url, big := openingServe(t, rpc), openingBook(t, 100_000)
	first, second := make(chan int, 1), make(chan int, 1)
	send := func(body string, to chan int) {
		out, err := http.Post(url+"preview", "application/json", strings.NewReader(body))
		if err != nil {
			to <- 0
			return
		}
		_ = out.Body.Close()
		to <- out.StatusCode
	}
	go send(big, first)
	rpc.arrived(t)
	// 前一份还没办完，等到时限就说明请求较多。
	code, got := openingPost(t, url+"submit", strings.NewReader(big))
	require.Equal(t, 429, code)
	require.Equal(t, "PER_BUSY", got["reason"])
	require.Empty(t, rpc.entered)
	// 单人的小文件不占名额，直接进入办理。
	go send(openingBook(t, 2000), second)
	rpc.arrived(t)
	close(rpc.hold)
	require.Equal(t, 200, <-first)
	require.Equal(t, 200, <-second)
	// 名额放开以后照常办理。
	code, _ = openingPost(t, url+"submit", strings.NewReader(big))
	require.Equal(t, 200, code)
}
