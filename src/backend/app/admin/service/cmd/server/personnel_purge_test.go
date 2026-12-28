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
		assertPurgeGateMiss(t, db.Client, miss)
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

// assertPurgeGateMiss 单项资格缺失时不得启动或执行首轮。
func assertPurgeGateMiss(t *testing.T, db *ent.Client, miss [2]string) {
	t.Helper()
	enablePersonnelWrites(t)
	t.Setenv(miss[0], miss[1])
	stop, running := startPersonnelPurge(db)
	if running {
		t.Fatal("资格不满足仍启动到期清除", miss)
	}
	stop()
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
	// 只缺整合工作台资格，其他写入与密钥条件不影响本例。
	stop, running := startPersonnelUploadSweep(db.Client)
	if running {
		t.Fatal("资格不满足仍启动暂存清理")
	}
	stop()
	if writes.Load() != 0 {
		t.Fatal("资格不满足仍尝试写库")
	}
}

// TestPersonnelScheduledSwitchOff 已有有效密钥也不得越过关停机启动到期或暂存任务。
func TestPersonnelScheduledSwitchOff(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	writes := rejectWrites(db.Client)
	t.Setenv("PLAT_PER_KEYS_FILE", wireKeyFile(t, "ASSET", "TEMP"))
	t.Setenv("PLAT_BOOKS", "1")
	t.Setenv("PLAT_WORKSPACE", "0")
	t.Setenv("PLAT_DIRECTORY_ONLY", "0")
	// 同一实写开关同时关闭两种任务，首轮也不得触碰任何数据。
	for _, start := range []func(*ent.Client) (func(), bool){startPersonnelPurge, startPersonnelUploadSweep} {
		stop, running := start(db.Client)
		if running {
			t.Fatal("开关关闭仍启动定时任务")
		}
		stop()
	}
	if writes.Load() != 0 {
		t.Fatal("开关关闭仍写入数据")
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
