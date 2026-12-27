// 送审、撤回、退回全走实际 HTTP，核对原修订、当前办理、任务、来源、在办和参与链。
package server_test

import (
	"bytes"
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	cl "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	rt "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0014Reopen 退回和主动撤回必须保留原受理和快照，自动建新稿并只关闭自己的在办。
func TestPER0014Reopen(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) {
			a, draft, d := docketTerms14(t)
			out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			original := db.HcmRevision.GetX(ctx, d.RevisionID)
			q, actor := approvalAction(out, action), a.reader
			if action == "RETURN" {
				q["reason"], actor = "请重新核对异动日", a.checker
			}
			// 当前操作者只有受理回执，不能从新稿读取他人改动。
			closed := approvalConfirm(t, actor, q)
			checkNewDraft14(t, db, original, d)
			again := actor.call(t, approvalPath+"change", q, 200)
			if closed["revisionId"] == out["revisionId"] || closed["revisionNo"] != "2" || closed["state"] != "DRAFT" || again["revisionId"] != closed["revisionId"] || closed["state"] != again["state"] {
				t.Fatal("退审回执与第一次开立的新稿不一致")
			}
			checkNewDraft14(t, db, original, d)
			a.checkReopenRetry14(t, actor, q, closed)
		})
	}
}

// checkNewDraft14 只关闭原修订，保留前序、来源、原件和审批意见，尚未重送时无新待办。
func checkNewDraft14(t *testing.T, db *ent.Client, old *ent.HcmRevision, d *ent.HcmPerDocket) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	current := db.HcmPerDocket.GetX(ctx, d.ID)
	if current.RevisionID == old.ID || current.Version <= d.Version || db.HcmCase.GetX(ctx, d.CaseID).CurrentNo != old.RevisionNo+1 ||
		db.HcmRevision.Query().Where(rt.CaseID(d.CaseID)).CountX(ctx) != 2 {
		t.Fatal("原单没有原子地转到下一未送稿")
	}
	closed := db.HcmRevision.GetX(ctx, old.ID)
	fresh := db.HcmRevision.GetX(ctx, current.RevisionID)
	checkReopenedVersions14(t, old, closed, fresh)
	// 原审批任务不再可办。
	if db.HcmPerExclusion.Query().OnlyX(ctx).ClosedAt == nil || db.HcmPerClaim.Query().Where(cl.RevisionID(old.ID)).OnlyX(ctx).State != "RELEASED" ||
		db.HcmPerClaim.Query().Where(cl.RevisionID(fresh.ID)).ExistX(ctx) || db.HcmTask.Query().Where(hcmtask.RevisionIDIn(old.ID, fresh.ID), hcmtask.State("OPEN")).ExistX(ctx) {
		t.Fatal("旧在办未释放或提前占用新稿")
	}
}

// checkReopenedVersions14 原件保持送审时的快照，新稿只能继承前序引用。
func checkReopenedVersions14(t *testing.T, old, closed, fresh *ent.HcmRevision) {
	t.Helper()
	if closed.AcceptNo == nil || *closed.AcceptNo != *old.AcceptNo || !bytes.Equal(closed.Snapshot, old.Snapshot) || fresh.PreviousID == nil || *fresh.PreviousID != old.ID ||
		fresh.ApprovalState != "DRAFT" || fresh.RevisionNo != old.RevisionNo+1 || fresh.FlowRuleID != nil || fresh.AcceptNo != nil || fresh.SubmittedAt != nil {
		t.Fatal("新稿冒用了已送稿信息或修改了原件")
	}
}

// checkReopenRetry14 重送后旧命令仍只返回当初的新稿号，不能冒用今天的进度。
func (a *termEnv) checkReopenRetry14(t *testing.T, actor *fixture, q, receipt object) {
	t.Helper()
	out := approvalConfirm(t, a.reader, approvalAction(receipt, "SUBMIT"))
	if out["state"] != "PENDING" || out["revisionNo"] != "2" {
		t.Fatal("重送没有独立受理")
	}
	old := actor.call(t, approvalPath+"change", q, 200)
	if old["state"] != "DRAFT" || old["version"] != "1" || old["revisionId"] != receipt["revisionId"] || old["acceptNo"] != "" || !reflect.DeepEqual(old, receipt) {
		t.Fatalf("旧命令回查泄露新受理号或错误重派，状态 %v，版本 %v，修订相符 %t，原受理 %q，现受理 %q", old["state"], old["version"], old["revisionId"] == receipt["revisionId"], receipt["acceptNo"], old["acceptNo"])
	}
}
