// 接手重送后，历任经办的专项授权不能重新取得本单操作权。
package server_test

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/pkg/entgo/viewer"
)

// formerTerms16 复用完整接手和转正目录，给旧方独立的取消和处置许可。
func formerTerms16(items []object) []object {
	all := transferTerms94(items)
	for _, item := range closingItems0017(items) {
		switch item["action"] {
		case "term_cancel", "term_cancel_confirm", "term_terminate":
			all = append(all, item)
		}
	}
	return all
}

// reassignedTerm16 旧人只失去经办权，乙接手并重送，由丙批准。
func reassignedTerm16(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, formerTerms16)
	next := a.approvalAgent(t, "regularize", "term_takeover", "term_execute")
	reasonVault0016(t, next)
	reasonVault0016(t, a.checker)
	for _, op := range []string{"term_return", "term_cancel", "term_execute"} {
		perDirect(t, a.fixture, a.account, op)
	}
	// 原经办的其他专项权限保留。
	for _, op := range []string{"term_cancel", "term_cancel_confirm", "term_execute", "term_terminate"} {
		perDirect(t, a.fixture, a.userID, op)
	}
	return a.returnAndApprove16(t, next)
}

// returnAndApprove16 在同一原单的直接新稿上真实换人。
func (a *termEnv) returnAndApprove16(t *testing.T, next *fixture) *closing0017 {
	t.Helper()
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	first := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	back := approvalAction(first, "RETURN")
	back["reason"] = "复查日期"
	fresh := approvalConfirm(t, a.checker, back)
	got := a.handover94(t, next, d, fresh)
	sent := approvalConfirm(t, next, approvalAction(got, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, db.HcmPerDocket.GetX(ctx, d.ID).RevisionID)
	return &closing0017{termEnv: a, officer: next, row: row, ready: ready}
}

// deniedFormer16 既查预览也查正式提交，拒绝优先于签名或状态判断。
func (a *closing0017) deniedFormer16(t *testing.T, q object) {
	t.Helper()
	if code := personnelHTTPCode(t, a.reader, approvalPath+"preview", q); code != 403 {
		t.Errorf("旧经办仍能预览 %v，响应 %d", q["action"], code)
	}
	q["requestId"], q["proof"] = "former-"+q["action"].(string), strings.Repeat("a", 64)
	if code := personnelHTTPCode(t, a.reader, approvalPath+"change", q); code != 403 {
		t.Errorf("旧经办仍进入写路径 %v，响应 %d", q["action"], code)
	}
}

// TestPER0016FormerHandler 旧人不可关闭首签，合格第三人仍可登记、回查和恢复。
func TestPER0016FormerHandler(t *testing.T) {
	a := reassignedTerm16(t)
	a.deniedFormer16(t, cancel0017(a.ready, "CANCEL"))
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	a.deniedFormer16(t, cancel0017(waiting, "CONFIRM_CANCEL"))
	lock := a.lock(t)
	a.deniedFormer16(t, entryAction(waiting, "BLOCK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" || e.State != "READY" {
		t.Fatal("旧方改变了首签或执行")
	}
	// 与旧经办的操作隔离，独立人可查原命令。
	q := entryAction(waiting, "BLOCK")
	blocked := approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	a.deniedFormer16(t, endRequest(blocked))
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.deniedFormer16(t, entryAction(blocked, "RESTORE"))
	approvalConfirm(t, a.checker, entryAction(blocked, "RESTORE"))
}

// TestPER0016FormerExit 旧经办保留离职执行权，交接后也不能登记受阻或恢复本单。
func TestPER0016FormerExit(t *testing.T) {
	a := setupTermCatalog(t, revisions46)
	next := a.approvalAgent(t, "exit", "exit_takeover", "exit_approve")
	reasonVault0016(t, next)
	perDirect(t, a.fixture, a.account, "exit_execute")
	sent := a.replaced94(t, next, "exit", "exit")
	ready := a.independent94(t, next, sent)
	// 锁期及处置均针对接手人重送并经第三人批准的当前修订。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, db.HcmPerDocket.Query().OnlyX(ctx).RevisionID)
	c := &closing0017{termEnv: a, officer: a.checker, row: row, ready: ready}
	lock := c.lockBusiness(t, "EXIT", a.day)
	c.deniedFormer16(t, entryAction(ready, "BLOCK"))
	c.exitReady0017(t)
	// 独立人可依法登记和恢复，旧人两次被拒均不得改变原执行。
	blocked := approvalConfirm(t, c.officer, entryAction(ready, "BLOCK"))
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	c.deniedFormer16(t, entryAction(blocked, "RESTORE"))
	c.blocked(t, blocked)
	approvalConfirm(t, c.officer, entryAction(blocked, "RESTORE"))
	c.exitReady0017(t)
}
