// 变更审计应逐行回指实际主键，不能拿雇佣编号代替状态或凭据编号。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPEROnboardHistory 从审计事件追溯入职写入的每条人事事实。
func TestPEROnboardHistory(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	event := db.HcmEvent.GetX(ctx, db.HcmPerEmployment.Query().OnlyX(ctx).LastEventID)
	got := map[string]bool{}
	// 每个对象的变更必须属于这次命令。
	for _, row := range db.HcmPerChange.Query().AllX(ctx) {
		if row.EventID != event.ID || event.CommandID == nil || row.CommandID != *event.CommandID || row.AfterRef == "" {
			t.Fatal("审计未绑定当前事件")
		}
		got[fmt.Sprintf("%s:%d", row.ObjectKind, row.ObjectID)] = true
	}
	verifyEntryHistory(t, db, got)
}

// verifyEntryHistory 核对正式记录与逐项凭据，无额外变更。
func verifyEntryHistory(t *testing.T, db *ent.Client, got map[string]bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	check := historyChecker(t, got)
	check("PERSON", db.HcmPerPerson.Query().OnlyIDX(ctx))
	check("EMPLOYMENT", db.HcmPerEmployment.Query().OnlyIDX(ctx))
	check("STATUS", db.HcmPerTerm.Query().OnlyIDX(ctx))
	check("SEGMENT", db.HcmPerSegment.Query().OnlyIDX(ctx))
	check("SEAT", db.HcmPerSeat.Query().OnlyIDX(ctx))
	// 每份依据和每一条标识归属分别核对。
	for _, id := range db.HcmPerBasis.Query().IDsX(ctx) {
		check("BASIS", id)
	}
	checkIdentifiers(t, db, check)
	if len(got) != 0 {
		t.Fatal("发现其他变更")
	}
}

// historyChecker 核对对象后从待核对集合移除。
func historyChecker(t *testing.T, got map[string]bool) func(string, int64) {
	t.Helper()
	return func(kind string, id int64) {
		k := fmt.Sprintf("%s:%d", kind, id)
		if !got[k] {
			t.Error("缺少行级变更", kind)
		}
		delete(got, k)
	}

}

// checkIdentifiers 核对工号原文及每份证据归属。
func checkIdentifiers(t *testing.T, db *ent.Client, check func(string, int64)) {
	t.Helper()
	staff := ""
	for _, r := range db.HcmPerIdentifier.Query().AllX(viewer.NewSystemViewerContext(t.Context())) {
		check("IDENTIFIER", r.ID)
		if r.Kind == "STAFF" {
			staff = r.ValueKey
		}
	}
	if staff != "0007" {
		t.Fatal("工号失真")
	}
}
