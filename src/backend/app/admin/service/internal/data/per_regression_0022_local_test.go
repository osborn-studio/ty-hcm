// PRD P54 联通仓储、识别服务与本机套接字。双方使用随机合成图片和合成姓名。
package data_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// refuseHTTP54 阻止并记录默认 HTTP 传输上的任何外发尝试。
type refuseHTTP54 struct {
	calls atomic.Int32 // 仅计次数，绝不保存请求体。
}

// RoundTrip 不建立任何外部连接。
func (g *refuseHTTP54) RoundTrip(*http.Request) (*http.Response, error) {
	g.calls.Add(1)
	return nil, errors.New("识别不得发送 HTTP 请求")
}

// TestPER0022P54Local 真实服务正常识别以及停用、失败、超时、重试均不得尝试 HTTP 外发。
func TestPER0022P54Local(t *testing.T) {
	for _, modes := range [][]string{{"正常"}, {"停用", "失败", "超时", "重试"}} {
		t.Run(modes[0], func(t *testing.T) {
			cfg := service.PaddleOCR("", true)
			repo, job, image := data.SceneP54(t, cfg.Version)
			g := &refuseHTTP54{}
			old := http.DefaultTransport
			http.DefaultTransport = g
			defer func() { http.DefaultTransport = old }()
			// 串行逐条检查同一张图，重试前不得自动产生已核验结果。
			for _, mode := range modes {
				source := local54{repo: repo, job: job, image: image}
				source.run(t, mode)
				require.Zero(t, g.calls.Load(), mode)
			}
			ctx := viewer.NewSystemViewerContext(t.Context())
			require.Zero(t, repo.Store.DB.HcmPerReview.Query().CountX(ctx))
			require.Equal(t, "DONE", repo.Store.DB.HcmPerRecognition.Query().OnlyX(ctx).State)
		})
	}
}

// local54 本例只允许将指定照片交给私有套接字中的本地替身。
type local54 struct {
	repo  data.RecognitionRepo // 独立测试库的真实上传和识别仓储。
	job   per.PhotoRequest     // 当前姓名与照片版本。
	image []byte               // 本次原图。
}

// run 每轮都采用新目录，错误响应和超时必须转人工，停用不允许取图。
func (s local54) run(t *testing.T, mode string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "p54")
	require.NoError(t, err)
	defer cleanup.Finish(func() error { return os.RemoveAll(dir) })
	cfg := service.PaddleOCR(dir, mode != "停用")
	cfg.Timeout = time.Second
	ctx := viewer.NewSystemViewerContext(t.Context())
	logs := s.repo.Store.DB.HcmPerViewLog
	before := logs.Query().CountX(ctx)
	finish := s.listen(t, dir, mode)
	hint, err := service.NewRecognitionService(s.repo, cfg).Run(ctx, s.job)
	require.NoError(t, err, mode)
	finish()
	// 正常和重试均应由本机读数得到一致，失败和超时没有替代读数。
	if mode == "正常" || mode == "重试" {
		require.Equal(t, per.Same, hint.Result, mode)
	} else {
		require.Equal(t, "请人工核对身份证人像面", hint.Instruction(), mode)
	}
	s.checkLogs(t, before, mode)
}

// checkLogs 开启时每次只取一张图，关闭时不触发查阅。
func (s local54) checkLogs(t *testing.T, before int, mode string) {
	t.Helper()
	want := before
	if mode != "停用" {
		want++
	}
	require.Equal(t, want, s.repo.Store.DB.HcmPerViewLog.Query().CountX(viewer.NewSystemViewerContext(t.Context())), mode)
}

// listen 停用不允许连接。其他模式下核对本机收到的完整帧且不输出照片。
func (s local54) listen(t *testing.T, dir, mode string) func() {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "reader.sock"), Net: "unix"})
	require.NoError(t, err)
	t.Cleanup(func() { cleanup.Finish(l.Close) })
	if mode == "停用" {
		return func() {
			require.NoError(t, l.SetDeadline(time.Now().Add(50*time.Millisecond)))
			c, err := l.Accept()
			if c != nil {
				cleanup.Finish(c.Close)
			}
			require.ErrorIs(t, err, os.ErrDeadlineExceeded)
		}
	}
	// 不允许在接收不到请求时永久挂起。
	require.NoError(t, l.SetDeadline(time.Now().Add(5*time.Second)))
	ok := make(chan bool, 1)
	go func() { ok <- s.reply(l, mode) }()
	return func() { require.True(t, <-ok, mode) }
}

// reply 单个字段代码、长度和原图必须完全相同，不接受账号、员工输入或业务上下文。
func (s local54) reply(l net.Listener, mode string) bool {
	c, err := l.Accept()
	if err != nil {
		return false
	}
	defer cleanup.Finish(c.Close)
	if !s.matchFrame(c) {
		return false
	}
	return answer54(c, mode)
}

// matchFrame 检查原始照片与帧内有效负载相同。
func (s local54) matchFrame(c net.Conn) bool {
	frame := make([]byte, 5+len(s.image))
	if c.SetDeadline(time.Now().Add(5*time.Second)) != nil {
		return false
	}
	_, err := io.ReadFull(c, frame)
	if err != nil || frame[0] != 'N' || int(binary.BigEndian.Uint32(frame[1:5])) != len(s.image) || !bytes.Equal(frame[5:], s.image) {
		return false
	}
	return true
}

// answer54 超时等待对端终止，失败返回不合格结果。
func answer54(c net.Conn, mode string) bool {
	var err error
	switch mode {
	case "超时":
		_, err = c.Read(make([]byte, 1))
		return errors.Is(err, io.EOF)
	case "失败":
		_, err = c.Write([]byte("!"))
	default:
		_, err = c.Write([]byte("=合成姓名甲"))
	}
	return err == nil
}
