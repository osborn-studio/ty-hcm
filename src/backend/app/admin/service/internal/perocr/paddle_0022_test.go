// 本地读数协议只允许一项字段，禁止把异常正文和不合格卡号当成有效提示。
package perocr

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// TestPER0022PaddleNumber 只核 OCR 读数，不对员工本人录入施加额外的提交限制。
func TestPER0022PaddleNumber(t *testing.T) {
	for _, value := range []string{"12345678901", "12345678901234567890", "0000000012345678", "00000000123451", "1234x56789012", "0000000000000000"} {
		out, err := parsed("CARD_NUMBER", []byte("="+value))
		if err != nil || !out.Obscured || out.Text != "" {
			t.Fatal("无效卡号未转人工")
		}
	}
	out, err := parsed("CARD_NUMBER", []byte("=0000 0000 1234 5674"))
	if err != nil || out.Obscured || out.Text != "0000000012345674" {
		t.Fatal("合法校验位被拒")
	}
}

// TestPER0022PaddleReply 超长、非法及诊断输出一概不泄露。
func TestPER0022PaddleReply(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("合成诊断"), {'=', 255}, []byte("=合成\n原文"), bytes.Repeat([]byte{'='}, 500)} {
		out, err := parsed("ID_NAME", raw)
		if err == nil || out.Text != "" {
			t.Fatal("不合法的响应带回正文")
		}
	}
}

// TestPER0022PaddlePath 拒绝网址、相对目录及开放目录，不经系统代理寻址。
func TestPER0022PaddlePath(t *testing.T) {
	for _, dir := range []string{"", "https://invalid.example", "@other", "../worker", os.TempDir()} {
		if _, err := endpoint(dir); err == nil {
			t.Fatal("跨越本机私有目录")
		}
	}
}

// TestPER0022PaddleTransport 伪本地进程回传、超时、意外退出均不把诊断当作读数。
func TestPER0022PaddleTransport(t *testing.T) {
	for _, mode := range []string{"成功", "超时", "崩溃"} {
		t.Run(mode, func(t *testing.T) { transport22(t, mode) })
	}
}

// transport22 这里只测字节管道，不把合成消息当照片。
func transport22(t *testing.T, mode string) {
	dir, err := os.MkdirTemp("", "p5")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(func() error { return os.RemoveAll(dir) })
	// 只监听测试自身的临时目录。
	l, err := net.Listen("unix", filepath.Join(dir, "reader.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(l.Close)
	checkTransport22(t, mode, dir, l)
}

// checkTransport22 超时与崩溃均不交出单项值。
func checkTransport22(t *testing.T, mode, dir string, l net.Listener) {
	timeout := time.Second
	if mode == "超时" {
		timeout = 80 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	// 不依赖主机已有服务。
	go response22(ctx, l, mode)
	out, err := exchange(ctx, dir, "ID_NAME", []byte("raw"))
	if (err == nil) != (mode == "成功") || (mode == "成功") != (out.Text == "合成人") {
		t.Fatal("本地传输判定错误")
	}
}

// response22 只在收到预期请求头和测试负载时返回一个字段。
func response22(ctx context.Context, l net.Listener, mode string) {
	c, err := l.Accept()
	if err != nil {
		return
	}
	defer cleanup.Finish(c.Close)
	// 校验整个字段请求，不接受多出来的请求参数。
	var b [8]byte
	if _, err = io.ReadFull(c, b[:]); err != nil || string(b[:]) != "N\x00\x00\x00\x03raw" {
		return
	}
	switch mode {
	case "成功":
		_, _ = c.Write([]byte("=合成人"))
	case "超时":
		<-ctx.Done()
	}
}

// TestPER0022PaddleSize 限制原件字节数和解码后像素总量，禁止超长单边图进入本机进程。
func TestPER0022PaddleSize(t *testing.T) {
	if validSize(8193, 1) || validSize(4096, 4096) || validSize(0, 1080) || !validSize(1080, 670) {
		t.Fatal("图片尺寸限制失效")
	}
	if _, err := Read(t.Context(), t.TempDir(), "ID_NAME", make([]byte, (20<<20)+1)); err == nil {
		t.Fatal("超限图片被接受")
	}
}

// TestPER0022TypeCode 只有明确的居民身份证才可交登记比对，未知种类及看不清均需人工核实。
func TestPER0022TypeCode(t *testing.T) {
	for _, raw := range []string{"=居民身份证", "=临时证件", "=证件", "?"} {
		got, err := parsed("ID_TYPE", []byte(raw))
		if raw == "=居民身份证" {
			if err != nil || got.Obscured || got.Text != "ID" {
				t.Error("未转换为登记类型码")
			}
		} else if err != nil || !got.Obscured || got.Text != "" {
			t.Error("未知类型作为可比对结果")
		}
	}
}
