//go:build perlive && linux

// 本文件用真实数据库触发器替换测试进程内的审计钩子，核对回滚与回查。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERAcceptanceLiveAudit 审计表首次写入在数据库内被拒绝，重启后回查原尝试且不重复派发。
func TestPERAcceptanceLiveAudit(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	live := perFaultArm(t, a.fixture, "audit")
	q := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	// 专属序列恰好取值一次，审计故障确由数据库触发器注入。
	if !live.once(t) || got["execution"] != "CHECKING" {
		t.Fatal("审计故障未回到待核", got["execution"])
	}
	noOnboard(t, a)
	// 重试原号不建人并可核实失败。
	restartPersonnel(t, a.reader)
	a.reader.call(t, approvalPath+"change", q, 200)
	perFaultConfirm(t, a, got)
	live.settled(t, func() { noOnboard(t, a) })
}

// perFaultConfirm 在新服务回查待核的原尝试，必须核实为未生效。
func perFaultConfirm(t *testing.T, a *approvalEnv, got object) {
	t.Helper()
	checked := approvalConfirm(t, a.reader, entryAction(got, "CHECK"))
	if checked["execution"] != "BLOCKED" || checked["issue"] != "FLOW_NOT_APPLIED" {
		t.Fatal("回查未核实原结果", checked["execution"], checked["issue"])
	}
}

// TestPERAcceptanceLiveRosterAudit 备注的审计写入在数据库内被拒绝，命令、事件和版本整笔回滚。
func TestPERAcceptanceLiveRosterAudit(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	live := perFaultArm(t, a.fixture, "audit")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before, events := db.HcmCommand.Query().CountX(ctx), db.HcmEvent.Query().CountX(ctx)
	a.reader.call(t, rosterPath+"note", in, 503)
	// 专属序列恰好取值一次，人员版本、命令与事件均未留下写入。
	if !live.once(t) || db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 || db.HcmCommand.Query().CountX(ctx) != before || db.HcmEvent.Query().CountX(ctx) != events {
		t.Fatal("失败未整笔回滚")
	}
	perFaultReplay(t, a, in)
	// 命令与事件各只多一笔，成功重送也只向审计表写入一行。
	if db.HcmEvent.Query().CountX(ctx) != events+1 || db.HcmCommand.Query().CountX(ctx) != before+1 || live.shots(t) != 2 {
		t.Fatal("重复记账")
	}
}

// perFaultReplay 同号重送成功后，再以同号重放和同号异义各发一次。
func perFaultReplay(t *testing.T, a *approvalEnv, in object) {
	t.Helper()
	a.reader.call(t, rosterPath+"note", in, 200)
	a.reader.call(t, rosterPath+"note", in, 200)
	in["note"] = "同号不同内容"
	a.reader.call(t, rosterPath+"note", in, 409)
}

// TestPERAcceptanceLiveTermsAudit 待遇审计写入在数据库内被拒绝，正式待遇和交接回滚，回查未生效。
func TestPERAcceptanceLiveTermsAudit(t *testing.T) {
	a := termCase(t)
	perDirect(t, a.fixture, a.userID, "pay_change")
	out := a.termApproved(t, a.termSource(t, "PAY_BASIS", "basis-42", 0))
	live := perFaultArm(t, a.fixture, "audit")
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	// 专属序列恰好取值一次，审计故障确由数据库触发器注入。
	if !live.once(t) || got["execution"] != "CHECKING" || (got["handoffId"] != nil && got["handoffId"] != "") {
		t.Fatalf("审计故障=%v 状态=%v 交接号=%#v", live.read(t).last, got["execution"], got["handoffId"])
	}
	a.checkCounts(t, 1, 0)
	// 在新服务回查未生效，不得重发。
	restartPersonnel(t, a.reader)
	perFaultConfirm(t, a.approvalEnv, got)
	live.settled(t, func() { a.checkCounts(t, 1, 0) })
}

// TestPERAcceptanceLiveTransferRollback 调动审计写入在数据库内被拒绝，接收与转出两侧一起回滚。
func TestPERAcceptanceLiveTransferRollback(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co2", a.day)
	live := perFaultArm(t, a.fixture, "audit")
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	// 专属序列恰好取值一次，审计故障确由数据库触发器注入。
	if !live.once(t) || got["execution"] != "CHECKING" {
		t.Fatal("未触发两侧回滚")
	}
	// 分别核对重启前后的原店状态。
	a.original(t)
	restartPersonnel(t, a.reader)
	perFaultConfirm(t, a.approvalEnv, got)
	live.settled(t, func() { a.original(t) })
}

// TestPERAcceptanceLiveTransferRestore 调动审计写入被拒绝后回查失败，独立授权恢复且原预约只转实一次。
func TestPERAcceptanceLiveTransferRestore(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	handler := a.recoveryAgent(t)
	out := a.authorize(t, "co1", a.day)
	live := perFaultArm(t, a.fixture, "audit")
	wait := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	// 专属序列恰好取值一次，首次派发的审计写入确被数据库拒绝。
	if !live.once(t) {
		t.Fatal("调动审计故障未触发")
	}
	perFaultRestore(t, a, wait, handler)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 1 {
		t.Fatal("重复实占")
	}
	a.contiguous(t)
}

// perFaultRestore 回查确认未生效后，由恢复代理重登、恢复原指令并再次派发。
func perFaultRestore(t *testing.T, a *transferEnv, wait object, handler *fixture) {
	t.Helper()
	blocked := approvalConfirm(t, a.reader, entryAction(wait, "CHECK"))
	// 核清未生效才允许恢复。
	handler.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	handler = perLoginHTTP(t, a.fixture, handler.login)
	ready := approvalConfirm(t, handler, entryAction(blocked, "RESTORE"))
	q := entryAction(ready, "DISPATCH")
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
}
