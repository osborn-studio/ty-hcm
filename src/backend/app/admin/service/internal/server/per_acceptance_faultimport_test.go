//go:build perlive && linux

// 本文件把导入预检的慢写入和报告中断移入数据库触发器，核对受理与恢复。
package server_test

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestPERAcceptanceLiveSlow 首次报告在数据库内停留超过普通请求时限，实传仍先返回受理。
func TestPERAcceptanceLiveSlow(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	live := perFaultArm(t, f, "slow")
	q := importSample()
	start := time.Now()
	accepted := f.call(t, importPath+"upload", q, 200)
	// 计时从真实上传开始，普通请求时限保持不变。
	if time.Since(start) >= 10*time.Second || accepted["state"] != "RECEIVED" {
		t.Fatal("受理被慢预检阻塞")
	}
	perFaultSlowDone(t, live, start)
	got := importResult(t, f, object{"objectId": "a", "requestId": q["requestId"]})
	// 原号回查沿用原时限，状态与批号均不因慢写入改变。
	if got["state"] != "WAITING" || got["batchId"] != accepted["batchId"] || time.Since(start) < perFaultSlowDelay {
		t.Fatal("超时回查异常")
	}
}

// perFaultSlowDone 从上传起有界等待十四秒，再以数据库时钟查证完成时刻与单次触发。
func perFaultSlowDone(t *testing.T, live *perFault, start time.Time) {
	t.Helper()
	live.awaitReport(t, start)
	// 报告行的创建与提交可见时刻均取自数据库时钟，差额即真实停留时长。
	age, created := live.report(t)
	if age < perFaultSlowDelay || !live.once(t) {
		t.Fatalf("报告未在数据库内单次停留 %v：创建于 %s，提交可见时已停留 %v", perFaultSlowDelay, created.Format(time.RFC3339Nano), age)
	}
	t.Logf("报告创建于 %s，提交可见时已停留 %v，专属序列取值一次", created.Format(time.RFC3339Nano), age)
}

// TestPERAcceptanceLiveRecovery 报告提交在数据库内中断一次，新进程重登后按原请求号恢复原批且不重复。
func TestPERAcceptanceLiveRecovery(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	live := perFaultArm(t, f, "report")
	q := importSample()
	accepted := f.call(t, importPath+"upload", q, 200)
	// 专属序列被取值后才确认中断，再以数据库读数核对未完成与租期届满。
	perFaultInterrupt(t, live, f)
	live.unfinished(t)
	restartPersonnel(t, f)
	checkRecovery(t, f, q, accepted)
	// 新进程只按原请求号补写一次报告，专属序列累计取值两次。
	if live.shots(t) != 2 {
		t.Fatal("恢复时报告重复写入")
	}
}

// perFaultInterrupt 等待后核验专属序列确已触发，再沿用原用例核对未完成并令租期届满。
func perFaultInterrupt(t *testing.T, live *perFault, f *fixture) {
	t.Helper()
	state := live.awaitFired(t)
	// 只有序列真实取值一次才置位，未触发或重复触发均不得继续恢复。
	var fired atomic.Bool
	fired.Store(state.called && state.last == 1)
	if !fired.Load() {
		t.Fatalf("报告故障未真实触发：已取值 %v 累计次数 %d", state.called, state.last)
	}
	expireImport(t, f, &fired)
}
