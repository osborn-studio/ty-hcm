// 假仓储控制每块传送前的实时资格和最后一块之后的回执。
package service

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// viewFake21 仅返回合成字节，不接入外部存储。
type viewFake21 struct {
	body     []byte    // 传输完须清空
	closed   bool      // 是否被撤权
	deadline time.Time // 绝对截止点
	reject   bool      // 授准未提交
	returned int       // 完整提交次数
	failed   int       // 失败次数
}

// Start 模拟第一笔事务已提交。
func (f *viewFake21) Start(_ context.Context, q per.ViewRequest) (per.ViewContent, error) {
	if f.reject {
		return per.ViewContent{}, errors.New("synthetic")
	}
	return per.ViewContent{Ticket: per.ViewTicket{Request: q, ReadKey: "synthetic-key"}, Bytes: f.body}, nil
}

// Continue 在每个有界写入之前重核实时资格。
func (f *viewFake21) Continue(context.Context, per.ViewTicket) (time.Time, error) {
	if f.closed {
		return time.Time{}, errors.New("synthetic")
	}
	return f.deadline, nil
}

// Returned 只能在写完且仍具资格时提交。
func (f *viewFake21) Returned(context.Context, per.ViewTicket) error {
	if f.closed {
		return errors.New("synthetic")
	}
	f.returned++
	return nil
}

// Failed 未交付完毕不允许确认为核看。
func (f *viewFake21) Failed(context.Context, per.ViewTicket) error { f.failed++; return nil }

// Shown 逐件展示回传。
func (f *viewFake21) Shown(context.Context, per.ViewTicket) error { return nil }

// request21 具体材料及版本。
func request21() per.ViewRequest {
	return per.ViewRequest{Asset: 12, Edition: 3, Route: per.ViewRoute{Tenant: 1, Book: 2, User: 3, Binding: 4,
		Case: 5, Revision: 6, OwnerEpoch: 7, Task: 8, Pool: 9, Step: 1, Generation: 2, Purpose: "APPROVAL"}}
}

// TestPER0021Interrupt 收到首块后撤权或到期，没有第二块或核看键。
func TestPER0021Interrupt(t *testing.T) {
	for _, reason := range []string{"撤权", "到期", "短写", "取消"} {
		t.Run(reason, func(t *testing.T) { interrupt21(t, reason) })
	}
}

// interrupt21 以可控写入回调推进截止点，不依赖机器时区和睡眠。
func interrupt21(t *testing.T, reason string) {
	f := &viewFake21{body: bytes.Repeat([]byte{1}, 256<<10)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	out := func(_ context.Context, p []byte) (int, error) {
		calls++
		return f.stop(reason, cancel, len(p)), nil
	}
	// 失败返回不得带出任何查阅键。
	key, err := (ViewService{Store: f}).Download(ctx, request21(), out)
	if err == nil || key != "" || calls != 1 || f.failed != 1 || f.returned != 0 || !bytes.Equal(f.body, make([]byte, len(f.body))) {
		t.Fatal("中断越权、遗留正文或形成已读")
	}
}

// stop 任一中断都只能交付一次受控长度。
func (f *viewFake21) stop(reason string, cancel context.CancelFunc, n int) int {
	switch reason {
	case "撤权":
		f.closed = true
	case "到期":
		f.deadline = time.Now().UTC()
	case "短写":
		return n - 1
	case "取消":
		cancel()
	}
	return n
}

// TestPER0021Committed 只有完整传输才交出本次随机键，重复合法请求仍实时核权。
func TestPER0021Committed(t *testing.T) {
	f := &viewFake21{reject: true}
	svc := ViewService{Store: f}
	var out bytes.Buffer
	send := func(_ context.Context, p []byte) (int, error) { return out.Write(p) }
	if key, err := svc.Download(t.Context(), request21(), send); err == nil || key != "" || out.Len() != 0 {
		t.Fatal("未授准先返回")
	}
	f.reject = false
	f.downloadTwice(t, svc)
}

// downloadTwice 下载地址不设次数限制，每次必须独立核查。
func (f *viewFake21) downloadTwice(t *testing.T, svc ViewService) {
	var out bytes.Buffer
	send := func(_ context.Context, p []byte) (int, error) { return out.Write(p) }
	for range 2 {
		f.body = bytes.Repeat([]byte{3}, 256<<10)
		out.Reset()
		key, err := svc.Download(t.Context(), request21(), send)
		if err != nil || key == "" || !bytes.Equal(out.Bytes(), bytes.Repeat([]byte{3}, 256<<10)) {
			t.Fatal("完整传送失败")
		}
	}
	// 每次完整返回都单独记一次。
	if f.returned != 2 || f.failed != 0 {
		t.Fatal("错误传送回执")
	}
}

// TestPER0021Receipt 回执必须带齐当前任务、本件及版本，普通预览无资格回执。
func TestPER0021Receipt(t *testing.T) {
	svc := ViewService{Store: &viewFake21{}}
	q := request21()
	ticket := per.ViewTicket{Request: q, ReadKey: "synthetic-key"}
	if svc.Displayed(t.Context(), ticket) != nil {
		t.Fatal("完整展示未受理")
	}
	bad := []per.ViewTicket{ticket, ticket, ticket, ticket, ticket}
	bad[0].Request.Route.Purpose = "PREVIEW"
	bad[1].Request.Route.Task = 0
	bad[2].Request.Asset = 0
	bad[3].Request.Edition = 0
	bad[4].ReadKey = ""
	// 在服务边界先核实结构，职责和所有权仍在事务内重验。
	for _, v := range bad {
		if svc.Displayed(t.Context(), v) == nil {
			t.Error("错误回执放行")
		}
	}
}

// TestPER0021LastChunk 最末块写完时撤权，仍须重验，不能凭原授准签发完整凭据。
func TestPER0021LastChunk(t *testing.T) {
	f := &viewFake21{body: []byte("synthetic")}
	svc := ViewService{Store: f}
	send := func(_ context.Context, p []byte) (int, error) {
		f.closed = true
		return len(p), nil
	}
	key, err := svc.Download(t.Context(), request21(), send)
	if err == nil || key != "" || f.failed != 1 || f.returned != 0 || !bytes.Equal(f.body, make([]byte, len(f.body))) {
		t.Fatal("末块失权后交出凭据或遗留正文")
	}
}
