// 离职到期停权与导出清理共用同一道人事真实写入开关，资格不满足时不启动、不写库。
package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPersonnelExitCutGate 任一资格条件不满足时不启动、不尝试写库；具备资格时启动并在退出前完成首轮。
func TestPersonnelExitCutGate(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	// 记录任何写库尝试并拒绝，资格不足时一次都不应出现。
	writes := rejectWrites(db.Client)
	// 任一条件不满足都不启动，也不写库。
	for _, miss := range [][2]string{{"PLAT_BOOKS", "0"}, {"PLAT_WORKSPACE", "0"}, {"PLAT_DIRECTORY_ONLY", "1"}} {
		enablePersonnelWrites(t)
		t.Setenv(miss[0], miss[1])
		assertExitCutNotStarted(t, db.Client, miss)
		if writes.Load() != 0 {
			t.Fatal("资格不满足仍尝试写库", miss)
		}
	}
	// 旧入口停用开关不参与这道门。
	enablePersonnelWrites(t)
	t.Setenv("PLAT_PER_LEGACY_DISABLED", "1")
	assertExitCutStarts(t, db.Client, writes)
}

// assertExitCutStarts 具备资格时启动并在退出前完成首轮；空库没有到期意图，不产生写入。
func assertExitCutStarts(t *testing.T, db *ent.Client, writes *atomic.Int32) {
	t.Helper()
	stop, running := startPersonnelExitCut(db)
	if !running {
		t.Fatal("具备资格时未启动到期停权")
	}
	stop()
	if writes.Load() != 0 {
		t.Fatal("没有到期意图仍产生写入")
	}
}

// assertExitCutNotStarted 资格不满足时启动函数不启动协程，停止函数是空操作。
func assertExitCutNotStarted(t *testing.T, db *ent.Client, miss [2]string) {
	t.Helper()
	stop, running := startPersonnelExitCut(db)
	if running {
		t.Fatal("资格不满足仍启动了到期停权", miss)
	}
	stop()
}

// rejectWrites 给客户端挂上拒绝一切写入的钩子，并累计写库尝试次数。
func rejectWrites(db *ent.Client) *atomic.Int32 {
	writes := &atomic.Int32{}
	db.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			writes.Add(1)
			return nil, errors.New("测试拒绝写入")
		})
	})
	return writes
}

// enablePersonnelWrites 打开人事真实写入开关的全部条件。
func enablePersonnelWrites(t *testing.T) {
	t.Helper()
	t.Setenv("PLAT_BOOKS", "1")
	t.Setenv("PLAT_WORKSPACE", "1")
	t.Setenv("PLAT_DIRECTORY_ONLY", "0")
}

// TestPersonnelTaskLifecycle 首轮立即执行并在停止前完成，间隔触发随取消结束。
func TestPersonnelTaskLifecycle(t *testing.T) {
	var runs atomic.Int32
	task := personnelTask{interval: time.Hour, code: "PER_TEST", run: func(context.Context, *ent.Client, time.Time) (int, error) {
		runs.Add(1)
		return 0, nil
	}}
	enablePersonnelWrites(t)
	stop, running := task.start(nil)
	if !running {
		t.Fatal("具备资格时未启动")
	}
	// 停止函数返回时，在途的首轮已经结束。
	stop()
	if runs.Load() != 1 {
		t.Fatal("首轮未在停止前完成", runs.Load())
	}
}

// TestPersonnelTaskRoundHolds 单轮失败或意外中断只记录，不向外抛出。
func TestPersonnelTaskRoundHolds(t *testing.T) {
	fails := personnelTask{code: "PER_TEST", run: func(context.Context, *ent.Client, time.Time) (int, error) {
		return 0, errors.New("合成单轮失败")
	}}
	fails.round(t.Context(), nil)
	crash := personnelTask{code: "PER_TEST", run: func(context.Context, *ent.Client, time.Time) (int, error) {
		panic("合成意外中断")
	}}
	crash.round(t.Context(), nil)
}
