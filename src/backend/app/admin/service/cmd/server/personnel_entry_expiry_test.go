// 专号到期停用与导出清理共用同一道人事真实写入开关，资格不足时不启动、不写库。
package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPersonnelEntryExpiryGate 任一资格条件不满足时不启动、不尝试写库；具备资格时启动并可在退出前停止。
func TestPersonnelEntryExpiryGate(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	// 记录任何写库尝试并拒绝，资格不足时一次都不应出现。
	writes := entryExpiryRejectWrites(db.Client)
	for _, miss := range [][2]string{{"PLAT_BOOKS", "0"}, {"PLAT_WORKSPACE", "0"}, {"PLAT_DIRECTORY_ONLY", "1"}} {
		requireEntryExpiryDenied(t, db.Client, writes, miss)
	}
	requireEntryExpiryReady(t, db.Client, writes)
}

// requireEntryExpiryDenied 缺任一资格条件时不启动且不写库。
func requireEntryExpiryDenied(t *testing.T, db *ent.Client, writes *atomic.Int32, miss [2]string) {
	t.Helper()
	entryExpiryEnableWrites(t)
	t.Setenv(miss[0], miss[1])
	stop, running := startPersonnelEntryExpiry(db)
	if running {
		t.Fatal("资格不满足仍启动了专号到期停用", miss)
	}
	// 即使失败退出也需释放停止回调且不留下写入。
	stop()
	if writes.Load() != 0 {
		t.Fatal("资格不满足仍尝试写库", miss)
	}
}

// requireEntryExpiryReady 资格齐备时空库启动不产生写入，并可在退出前停止。
func requireEntryExpiryReady(t *testing.T, db *ent.Client, writes *atomic.Int32) {
	t.Helper()
	// 旧入口停用开关不参与这道门，空库启动也不产生写入。
	entryExpiryEnableWrites(t)
	t.Setenv("PLAT_PER_LEGACY_DISABLED", "1")
	stop, running := startPersonnelEntryExpiry(db)
	if !running {
		t.Fatal("具备资格时未启动专号到期停用")
	}
	stop()
	if writes.Load() != 0 {
		t.Fatal("没有到期任务仍产生写入")
	}
}

// entryExpiryRejectWrites 给客户端挂上拒绝一切写入的钩子，并累计写库尝试次数。
func entryExpiryRejectWrites(db *ent.Client) *atomic.Int32 {
	writes := &atomic.Int32{}
	db.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			writes.Add(1)
			return nil, errors.New("测试拒绝写入")
		})
	})
	return writes
}

// entryExpiryEnableWrites 打开人事真实写入开关的全部条件。
func entryExpiryEnableWrites(t *testing.T) {
	t.Helper()
	t.Setenv("PLAT_BOOKS", "1")
	t.Setenv("PLAT_WORKSPACE", "1")
	t.Setenv("PLAT_DIRECTORY_ONLY", "0")
}
