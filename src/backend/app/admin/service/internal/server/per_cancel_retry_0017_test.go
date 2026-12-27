// 在真实双人取消上验证旧确认、原人失权、同键重试和新一轮提出的隔离。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017StaleCancel 先受阻再恢复后，迟到的旧确认不得碰新首签。
func TestPER0017StaleCancel(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	old := pendingAction(t, a.officer, cancel0017(first, "CONFIRM_CANCEL"))
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(first, "BLOCK"))
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	ready := approvalConfirm(t, a.officer, entryAction(blocked, "RESTORE"))
	// 仍由同一对签署人办理，不能靠换人识别过期二签。
	fresh := approvalConfirm(t, a.checker, cancel0017(ready, "CANCEL"))
	current := db.HcmPerDecision.Query().Where(hcmperdecision.State("WAITING")).OnlyX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
	if got := db.HcmPerDecision.GetX(ctx, current.ID); got.State != "WAITING" || got.Version != current.Version {
		t.Fatal("旧复核作废了恢复后新提出的取消")
	}
	a.officer.call(t, approvalPath+"change", old, 409)
	approvalConfirm(t, a.officer, cancel0017(fresh, "CONFIRM_CANCEL"))
	a.closed(t)
}

// TestPER0017InvalidCancelReplay 首签失权后拒绝结果按复核人的命令号回读，不得变成成功。
func TestPER0017InvalidCancelReplay(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	old := pendingAction(t, a.officer, cancel0017(first, "CONFIRM_CANCEL"))
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_cancel")).OnlyX(ctx)
	revokePolicy11(t, a.approvalEnv, object{"id": g.ID, "version": g.Version})
	// 首签确已失权，必须退回原请求并保留一次拒绝证据。
	a.officer.call(t, approvalPath+"change", old, 409)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("失权的首签仍可复核")
	}
	a.officer.call(t, approvalPath+"change", old, 409)
	if db.HcmPerEvidence.Query().Where(hcmperevidence.EventKeyHasPrefix("INVALID-")).CountX(ctx) != 1 {
		t.Fatal("失效二签没有唯一拒绝证据")
	}
}

// TestPER0017UnmatchedCancel 同执行版本也不能以无关预览作废当前仍获权的首签。
func TestPER0017UnmatchedCancel(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	bad := pendingAction(t, a.officer, cancel0017(first, "CONFIRM_CANCEL"))
	bad["reason"] = "另一次复核的原因"
	a.officer.call(t, approvalPath+"change", bad, 409)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("失配的签署作废了当前首签")
	}
	approvalConfirm(t, a.officer, cancel0017(first, "CONFIRM_CANCEL"))
	a.closed(t)
}
