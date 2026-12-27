// 在真实审批池核对原单期间，锁定只禁止推进，不阻止合法撤回和退回。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015LockedSubmit 目标公司在预览之后启锁，同店换公司也不能建立在办和任务。
func TestPER0015LockedSubmit(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	a.transferGrant(t, a.account, "transfer_execute", "a")
	seedMatrix12(t, a.approvalEnv, "co2")
	(matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a.approvalEnv, "co2")
	draft, d := a.companyMove15(t)
	q := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.moveLock15(t, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	// 两侧日期都须复核，原公司的旧核算依据仍允许。
	a.reader.call(t, approvalPath+"change", q, 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).ExistX(ctx) ||
		db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("目标公司已锁仍受理调动")
	}
}

// TestPER0015LockedReceive 跨店调动首步接收遇到异动锁应保留原步骤，提交人仍可撤回。
func TestPER0015LockedReceive(t *testing.T) {
	a, _ := readyRoute15(t)
	a.transferGrant(t, a.account, "transfer_execute", "a")
	a.transferGrant(t, a.userID, "transfer_withdraw", "a")
	a.transferGrant(t, a.userID, "transfer_withdraw", "b")
	draft, d := (storeRoute15{"TRANSFER", false}).register(t, a)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := &closing0017{termEnv: a.termEnv, row: db.HcmRevision.GetX(ctx, d.RevisionID)}
	c.lock(t)
	// 保留原接收待办，不得提前派给终审。
	a.checker.call(t, approvalPath+"change", q, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if task.State != "OPEN" || task.NodeCode != "receive" {
		t.Fatal("锁定后推进了接收步骤")
	}
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
}

// TestPER0015LockedApproval 转正终审遇到生效日锁，不能建执行，退回须照常开新稿。
func TestPER0015LockedApproval(t *testing.T) {
	a := setupTermCatalog(t, termReturn0016)
	a.publishTerms(t)
	perDirect(t, a.fixture, a.account, "term_return")
	draft, d := termDocket0015(t, a)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := &closing0017{termEnv: a, row: db.HcmRevision.GetX(ctx, d.RevisionID)}
	c.lock(t)
	a.checker.call(t, approvalPath+"change", q, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	if db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("锁定后仍建执行")
	}
	// 审批人按原许可退回，不依赖解除锁定。
	back := approvalAction(sent, "RETURN")
	back["reason"] = "核对锁定日期"
	if got := approvalConfirm(t, a.checker, back); got["state"] != "DRAFT" || got["revisionNo"] != "2" {
		t.Fatal("锁期阻断退回")
	}
}
