//go:build perload && perloadtool

// 供 scripts/per-0069.sh 显式执行，普通测试不装配容量数据。
package localdb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPER0069Tool 大规模仅由脚本显式启动，实际数据在同一随机模式内使用。
func TestPER0069Tool(t *testing.T) {
	mode, dir := os.Getenv("PER_0069_MODE"), os.Getenv("PER_0069_OUTPUT")
	if dir == "" || !allowedMode69(mode) {
		t.Fatal("需指定脚本模式和新输出目录")
	}
	if mode == "sample" {
		d := install69(t)
		if err := seedMixed69(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		verifyMixed69(t, d)
		t.Log("独立合成样本通过兼岗、支援、离职和待入职核对")
	}
	// 正式计时仍使用原规模和原结构，混合样本不计入耗时。
	p, raw := prepare69(t, loadScale69(mode != "sample"))
	if err := saveFile69(dir, raw); err != nil {
		t.Fatal(err)
	}
	p.exercise(t, raw, mode)
}

// TestPER0069Output 空模式和无意覆盖上次样本均应拒绝。
func TestPER0069Output(t *testing.T) {
	if allowedMode69("") || allowedMode69("full") || !allowedMode69("sample") || !allowedMode69("generate") || !allowedMode69("measure") {
		t.Fatal("模式错误")
	}
	// 两次生成同名文件时，保留首份原件。
	dir := t.TempDir()
	if err := saveFile69(dir, []byte("initial")); err != nil {
		t.Fatal(err)
	}
	if err := saveFile69(dir, []byte("replace")); err == nil {
		t.Fatal("覆盖上一轮输出")
	}
	got, err := os.ReadFile(filepath.Join(dir, "hire.xlsx"))
	if err != nil || string(got) != "initial" {
		t.Fatal("原样本损坏")
	}
}

// allowedMode69 防止拼写错误误触发大规模运行。
func allowedMode69(mode string) bool {
	return mode == "sample" || mode == "generate" || mode == "measure"
}

// saveFile69 只在脚本新建的私有目录中追加一份合成工作簿。
func saveFile69(dir string, raw []byte) error {
	f, e := os.OpenFile(filepath.Join(dir, "hire.xlsx"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(raw)
	return errors.Join(e, f.Close())
}

// exercise 预检和读负载分开测量。记录内部耗时，不对正式验收作结论。
func (p probe69) exercise(t *testing.T, raw []byte, mode string) {
	t.Helper()
	t.Logf("内部诊断 模式=%s 人=%d 店=%d 段=%d 新人=%d 文件字节=%d", mode, p.s.people, p.s.stores, p.s.people*p.s.spans, p.s.hires, len(raw))
	file := p.previewTime(t.Context(), raw)
	file.report(t, "预检")
	if !file.good() || mode == "measure" && !file.pass(time.Minute) {
		t.Fatal("预检失败或超时")
	}
	if mode == "generate" {
		return
	}
	p.measure(t, mode)
}

// measure 小样本只查数据和错误计数，不判定容量。
func (p probe69) measure(t *testing.T, mode string) {
	t.Helper()
	cfg := schedule69(mode == "measure")
	t.Logf("并发=%d 预热=%s 测量窗口=%s", cfg.users, cfg.warm, cfg.window)
	m, e := cfg.run(t.Context(), p.list, func(ctx context.Context, n int) error { return p.detail(ctx, n%p.s.people) })
	m.list.report(t, "列表")
	m.detail.report(t, "详情")
	if e != nil || !m.list.good() || !m.detail.good() || mode == "measure" && !m.pass() {
		t.Fatal("预热、读取或耗时检查失败")
	}
}

// previewTime 单次完整预检，生成 XLSX 和准备样本不占预检时间。
func (p probe69) previewTime(ctx context.Context, raw []byte) sample69 {
	var result sample69
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	start := time.Now()
	err := p.preflight(ctx, raw)
	elapsed := time.Since(start)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || elapsed > time.Minute {
		err = context.DeadlineExceeded
	}
	result.record(elapsed, err)
	return result
}

// report 仅记录成功耗时和分类计数，禁止输出数据行。
func (s sample69) report(t *testing.T, label string) {
	t.Helper()
	t.Logf("%s 成功=%d 失败=%d 超时=%d 缺测人数=%d P95=%s", label, len(s.times), s.failed, s.timeouts, s.missing, s.p95())
}
