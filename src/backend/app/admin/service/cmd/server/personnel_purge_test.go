// 资料到期封闭、清除、混件接办和导入暂存清理与离职停权共用同一道人事实写开关。
package main

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPersonnelPurgeGate 任一资格条件不满足时不启动、不写库；具备资格时启动并在退出前完成首轮。
func TestPersonnelPurgeGate(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	writes := rejectWrites(db.Client)
	for _, miss := range [][2]string{{"PLAT_BOOKS", "0"}, {"PLAT_WORKSPACE", "0"}, {"PLAT_DIRECTORY_ONLY", "1"}} {
		enablePersonnelWrites(t)
		t.Setenv(miss[0], miss[1])
		stop, running := startPersonnelPurge(db.Client)
		if running {
			t.Fatal("资格不满足仍启动到期清除", miss)
		}
		stop()
	}
	// 未登记企业密钥时不启动协程也不写库，正式写入保持关闭。
	enablePersonnelWrites(t)
	stop, running := startPersonnelPurge(db.Client)
	if running {
		t.Fatal("未登记密钥仍启动到期清除")
	}
	stop()
	if writes.Load() != 0 {
		t.Fatal("资格或密钥不满足仍尝试写库")
	}
}

// TestPersonnelUploadSweepGate 暂存清理使用同一道门，未满足资格时不启动、不写库。
func TestPersonnelUploadSweepGate(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	writes := rejectWrites(db.Client)
	enablePersonnelWrites(t)
	t.Setenv("PLAT_WORKSPACE", "0")
	stop, running := startPersonnelUploadSweep(db.Client)
	if running {
		t.Fatal("资格不满足仍启动暂存清理")
	}
	stop()
	if writes.Load() != 0 {
		t.Fatal("资格不满足仍尝试写库")
	}
}

// TestPersonnelScheduledTaskLifecycle 新任务首轮立即执行，停止返回时在途轮次已经结束。
func TestPersonnelScheduledTaskLifecycle(t *testing.T) {
	var runs int
	task := personnelTask{interval: time.Hour, budget: time.Second, code: "PER_TEST", run: func(context.Context, *ent.Client, time.Time) (int, error) {
		runs++
		return 0, nil
	}}
	enablePersonnelWrites(t)
	stop, running := task.start(nil)
	if !running {
		t.Fatal("具备资格时未启动")
	}
	stop()
	if runs != 1 {
		t.Fatal("首轮未在停止前完成", runs)
	}
}
