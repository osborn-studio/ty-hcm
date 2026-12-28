//go:build perload

// 0069 以已有测量脚本为唯一数据源，拒绝失败、超时、漏样本与截断的报告。
package server_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestPER0069Load 空白或不完整的报告不能通过。
func TestPER0069Load(t *testing.T) {
	if validReport69("sample", "") {
		t.Fatal("空报告达标")
	}
	measure69(t)
}

// measure69 仅从同一源码树调用第九批原脚本，临时目录随本次测量自动清理。
func measure69(t *testing.T) {
	mode := os.Getenv("PER_0069_MODE")
	if mode != "sample" && mode != "measure" {
		t.Fatal("须显式选择 sample 或 measure")
	}
	dir := filepath.Join(t.TempDir(), "report")
	cmd := exec.CommandContext(t.Context(), "./scripts/per-0069.sh", mode, dir)
	cmd.Dir = filepath.Join("..", "..", "..", "..", "..")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("原测量脚本未成功完成", err)
	}
	// 只输出已核准的汇总指标，避免把失败的子进程输出作为验收依据。
	if !validReport69(mode, string(out)) {
		t.Fatal("容量报告不完整或不达标")
	}
	verifyOutput69(t, dir, string(out))
}

// verifyOutput69 交叉校验产物字节数与本次汇总。
func verifyOutput69(t *testing.T, dir, out string) {
	info, err := os.Stat(filepath.Join(dir, "hire.xlsx"))
	ensure(t, err)
	if !info.Mode().IsRegular() || info.Size() <= 0 || !strings.Contains(out, "文件字节="+strconv.FormatInt(info.Size(), 10)+"\n") {
		t.Fatal("样本文件不符")
	}
	for _, line := range metrics69.FindAllStringSubmatch(out, -1) {
		t.Logf("%s 成功=%s 失败=0 超时=0 缺测人数=0 P95=%s", line[1], line[2], line[3])
	}
}

// metrics69 任一错误、超时、缺测或无记录均不能进入达标分位。
var metrics69 = regexp.MustCompile(`(?m)(预检|列表|详情) 成功=([1-9][0-9]*) 失败=0 超时=0 缺测人数=0 P95=(\S+)$`)

// validReport69 生成规模、实际读者、预热时长和完整成功必须属于同一次运行。
func validReport69(mode, out string) bool {
	if !shape69(mode, out) {
		return false
	}
	return results69(mode, out)
}

// shape69 固定原测量脚本的两种负载边界。
func shape69(mode, out string) bool {
	size, window := "模式=sample 人=6 店=3 段=30 新人=6 ", "并发=2 预热=0s 测量窗口=0s\n"
	if mode == "measure" {
		size, window = "模式=measure 人=10000 店=100 段=50000 新人=10000 ", "并发=50 预热=10s 测量窗口=5m0s\n"
	} else if mode != "sample" {
		return false
	}
	return strings.Count(out, "内部诊断 ") == 1 && strings.Contains(out, size) && strings.Contains(out, window)
}

// results69 不接受错误、重叠、错序或缺少某个操作的测量报告。
func results69(mode, out string) bool {
	// 排除失败后拼接成功尾部、重复报告和被跳过的运行。
	if strings.Count(out, " 成功=") != 3 || strings.Count(out, "--- PASS: TestPER0069Tool (") != 1 || strings.Contains(out, "FAIL") || strings.Contains(out, "SKIP") {
		return false
	}
	rows := metrics69.FindAllStringSubmatch(out, -1)
	if len(rows) != 3 {
		return false
	}
	for i, name := range []string{"预检", "列表", "详情"} {
		if rows[i][1] != name || !budget69(mode, rows[i]) {
			return false
		}
	}
	return true
}

// budget69 预检必须完整成功一次，正式读数须覆盖所有读者并各自满足时限。
func budget69(mode string, row []string) bool {
	n, err := strconv.Atoi(row[2])
	d, e := time.ParseDuration(row[3])
	if err != nil || e != nil || d <= 0 {
		return false
	}
	if row[1] == "预检" {
		return n == 1 && d <= time.Minute
	}
	if mode == "sample" {
		return n == 2 && d <= 10*time.Second
	}
	return n >= 50 && d <= 2*time.Second
}

// TestPER0069Report 只用合成汇总验证界值，不启动正式压力。
func TestPER0069Report(t *testing.T) {
	const ok = `内部诊断 模式=measure 人=10000 店=100 段=50000 新人=10000 文件字节=1
预检 成功=1 失败=0 超时=0 缺测人数=0 P95=1m0s
并发=50 预热=10s 测量窗口=5m0s
列表 成功=50 失败=0 超时=0 缺测人数=0 P95=2s
详情 成功=50 失败=0 超时=0 缺测人数=0 P95=2s
--- PASS: TestPER0069Tool (312.00s)
`
	if !validReport69("measure", ok) || validReport69("sample", ok) {
		t.Fatal("正式规模或边界错误")
	}
	// 逐一破坏汇总，防止只核对子进程状态。
	for old, next := range map[string]string{"失败=0": "失败=1", "超时=0": "超时=1", "缺测人数=0": "缺测人数=1", "成功=50": "成功=49", "5m0s": "4m59s", "1m0s": "60.001s", "P95=2s": "P95=2001ms", "详情": "列表", "PASS": "SKIP"} {
		if validReport69("measure", strings.Replace(ok, old, next, 1)) {
			t.Fatal("异常报告达标", old)
		}
	}
}
