// 已确认后的恢复通过独立的更正申请办理。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// exitCatalog53 原离职审批人须另外具备离职更正资格。
func exitCatalog53(items []object) []object {
	items = exitCatalog51(items)
	for _, action := range []string{"restore_exit", "restore_exit_approve"} {
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		profile := approvalProfile("approve", fields)
		if action == "restore_exit" {
			fields["term"] = []string{"write"}
			profile = object{"flow": "submit", "node": "submit", "states": []string{"DRAFT"}, "fields": fields}
		}
		items = append(items, object{"id": "per." + action, "action": action, "name": action, "resource": "personnel", "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// cutEntry53 停权入口：既有夹具直写外部回执，新用例只走真实处理器。
type cutEntry53 func(*closing0017, *testing.T)

// restoredEnv53 使用 0051 实际确认，原申报和交接不由夹具拼接。
func restoredEnv53(t *testing.T, offset int) (*closing0017, object) {
	t.Helper()
	return restoredCatalog53(t, offset, exitCatalog53)
}

// restoredEnv53Processor 停权改由真实处理器执行，其余仍用既有正式确认和更正入口。
func restoredEnv53Processor(t *testing.T, offset int) (*closing0017, object) {
	t.Helper()
	return restoredCatalog53Cut(t, offset, exitCatalog53, (*closing0017).processorCut51)
}

// restoredCatalog53 让涉及再次改期的用例单独配置退回权限。
func restoredCatalog53(t *testing.T, offset int, catalog func([]object) []object) (*closing0017, object) {
	t.Helper()
	return restoredCatalog53Cut(t, offset, catalog, (*closing0017).actualCut51)
}

// restoredCatalog53Cut 按指定停权入口准备已停权后的更正环境。
func restoredCatalog53Cut(t *testing.T, offset int, catalog func([]object) []object, cut cutEntry53) (*closing0017, object) {
	t.Helper()
	a := prepareTermCatalog(t, catalog)
	a.day = a.day.AddDate(0, 0, offset)
	c := scheduledExit53(t, a, offset)
	ctx := viewer.NewSystemViewerContext(t.Context())
	uid := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	grantExit53(t, a.fixture, float64(uid), "confirm_exit")
	// 终审成功才会在关联审批池生成更正待办。
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	cut(c, t)
	orig := entryAction(c.ready, "CONFIRM_EXIT")
	done := approvalConfirm(t, c.officer, orig)
	done["confirmationKey"] = orig
	grantExit53(t, a.fixture, a.userID, "restore_exit")
	perDirect(t, a.fixture, a.account, "restore_exit_approve")
	return c, done
}

// processorCut51 由真实到期停权处理器执行本代意图，原安排最后工作日已过，按数据库实际时刻判断。
func (a *closing0017) processorCut51(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, err := directory.RunExitCut(ctx, tx, task)
		return err
	}).Err)
}

// grantExit53 授权明确覆盖合成测试原业务日和当前核查日。
func grantExit53(t *testing.T, f *fixture, id any, action string) {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	q["itemId"] = "per." + action
	q["dateFrom"] = time.Now().UTC().AddDate(0, 0, -7).Format(time.DateOnly)
	grantDocument(t, directApproval(t, f, q))
	directCommit(t, f, q)
}

// scheduledExit53 补办沿用原建单、审批和登记路径，仅调整合成账号的授权日期范围。
func scheduledExit53(t *testing.T, a *termEnv, offset int) *closing0017 {
	t.Helper()
	if offset == 0 {
		return approvedExit0017(t, a.priorJob(t))
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmDirectGrant.Update().Where(hcmdirectgrant.ItemIDIn("per.entry", "per.upload", "per.approve", "per.roster")).SetDateFrom(a.day.AddDate(0, 0, -1)).AddVersion(1).ExecX(ctx)
	a.priorJob(t)
	originalUse0033(t, a)
	officer := a.approvalAgent(t, "exit_execute", "exit_terminate")
	grantExit53(t, a.fixture, a.userID, "exit")
	grantExit53(t, a.fixture, a.account, "exit_approve")
	// 仍由独立审批人完成原离职。
	a.allowPeriod(t, "", "")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	row := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	c := &closing0017{termEnv: a, officer: officer, row: db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)}
	c.registerAs(t, "EXIT")
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	return c
}

// correction53 延后和撤销两种请求使用独立字段。
func correction53(done object, last string) object {
	q := entryAction(done, "RESTORE_EXIT")
	q["reason"] = "合成离职日期更正"
	q["exitChange"] = object{"lastDay": last, "revoke": last == ""}
	return q
}

// TestPER0053Revoke 撤销只恢复主岗和实占，原执行保持已生效且无第二份待确认。
func TestPER0053Revoke(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := correction53(done, "")
	sent := approvalConfirm(t, a.reader, q)
	q["exitChange"] = object{"lastDay": a.day.AddDate(0, 0, 4).Format(time.DateOnly)}
	a.reader.call(t, approvalPath+"change", q, 409)
	out := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	if out["execution"] != "APPLIED" || j.ValidUntil != nil || j.ExitRef != nil || db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).ExistX(ctx) {
		t.Fatal("未撤销")
	}
	// 原离职终态不改，实占仅补前次释放差额。
	if db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx).State != "APPLIED" || db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 1 {
		t.Fatal("重写旧执行或占用错误")
	}
}

// TestPER0053RevokeAfterProcessorCut 到期停权由真实处理器执行后仍可按更正撤销恢复在职，且不重复停权。
func TestPER0053RevokeAfterProcessorCut(t *testing.T) {
	a, done := restoredEnv53Processor(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 停权结果来自真实处理器：实际时刻和成功回执齐全。
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	if cut.CutAt == nil || task.State != "SUCCESS" || task.Attempt != 1 || task.ReceiptKey == nil || task.ReceiptRef == nil {
		t.Fatal("真实处理器未写出停权结果")
	}
	// 停权后本人已无权发起更正，改由独立经办提交，审批人不变。
	uid := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	grantExit53(t, a.fixture, float64(uid), "restore_exit")
	sent := approvalConfirm(t, a.officer, correction53(done, ""))
	out := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	if out["execution"] != "APPLIED" || j.ValidUntil != nil || j.ExitRef != nil || db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).ExistX(ctx) {
		t.Fatal("处理器停权后未恢复在职")
	}
	// 原停权只执行一次，恢复不改写旧回执。
	again := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	if again.ID != task.ID || again.State != "SUCCESS" || again.Attempt != 1 || *again.ReceiptKey != *task.ReceiptKey {
		t.Fatal("恢复重复停权或改写旧回执")
	}
}

// TestPER0053Future 同一事务另立已批准待确认，不复用原号。新安排可再次改期。
func TestPER0053Future(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	last := a.day.AddDate(0, 0, 4).Format(time.DateOnly)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	a.lossBeforeApproval53(t, sent)
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	r := db.HcmRevision.Query().Where(hcmrevision.ID(cut.RevisionID)).OnlyX(ctx)
	if cut.State != "PENDING" || cut.LastDay.Format(time.DateOnly) != last || cut.RevisionID == a.row.ID || r.ApprovalState != "APPROVED" || *r.AcceptNo == approved["acceptNo"] || r.CaseID == a.row.CaseID {
		t.Fatal("新待确认未独立冻结")
	}
	// 再改期必须识别本次新安排的提交人。
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(r.ID)).OnlyX(ctx)
	if e.State != "READY" || e.InitiatorBindingID != cut.SubmitBindingID || cut.SubmitBindingID != *r.SubmitterBindingID {
		t.Fatal("原提交绑定错误")
	}
	perDirect(t, a.fixture, a.userID, "reschedule_exit")
	a.ready = object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": "1", "version": fmt.Sprint(r.Version), "generation": 0, "executionVersion": fmt.Sprint(e.Version)}
	a.reader.call(t, approvalPath+"preview", a.change52("RESCHEDULE_EXIT"), 403)
	db.HcmDirectGrant.Update().Where(hcmdirectgrant.ItemID("per.reschedule_exit")).SetDateTo(a.day.AddDate(0, 0, 7)).AddVersion(1).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", a.change52("RESCHEDULE_EXIT"), 200)
}

// TestPER0053Race 同一最新确认两次更正只接受一份。
func TestPER0053Race(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	pair := *a.approvalEnv
	pair.fixture, pair.checker = a.reader, a.reader
	first := pendingAction(t, a.reader, correction53(done, ""))
	second := pendingAction(t, a.reader, correction53(done, a.day.AddDate(0, 0, 3).Format(time.DateOnly)))
	pair.compete(t, first, second)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerDocket.Query().Where(hcmperdocket.Kind("RESTORE_EXIT")).CountX(ctx) != 1 || db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "CONFIRMED" {
		t.Fatal("并发更正覆盖原单")
	}
}

// TestPER0053History 只补过去期间时，现行结果仍然离职，并以本次末日作为后续更正基准。
func TestPER0053History(t *testing.T) {
	a, done := restoredEnv53(t, -3)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	last := a.day.AddDate(0, 0, 1).Format(time.DateOnly)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	c := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	if c.State != "CONFIRMED" || c.LastDay.Format(time.DateOnly) != last || j.ExitRef == nil || !j.ValidUntil.Equal(a.day.AddDate(0, 0, 2)) {
		t.Fatal("历史补回改变在职状态")
	}
	// 确认的同键回查应当保持原业务日期。
	again := a.officer.call(t, approvalPath+"change", done["confirmationKey"].(object), 200)
	if again["assignmentLast"] != done["assignmentLast"] {
		t.Fatal("更正后重放改写原确认结果")
	}
	// 不能回退至旧末日，也不能派发新截止。
	a.reader.call(t, approvalPath+"preview", correction53(done, last), 409)
	if db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).ExistX(ctx) || db.HcmPerDelivery.Query().CountX(ctx) != 1 {
		t.Fatal("历史不应恢复在职")
	}
}

// TestPER0053Blocked 终审前出现锁期只保留原离职和未通过的更正，不产生新增占用。
func TestPER0053Blocked(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, 1))
	a.checker.call(t, approvalPath+"change", q, 409)
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "CONFIRMED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" {
		t.Fatal("失败仍修改原单或保留了新增差额")
	}
}

// TestPER0053ConfirmAgain 延后后的新确认可正常结束工作，不重复发送既有交接。
func TestPER0053ConfirmAgain(t *testing.T) {
	a, done := restoredEnv53(t, -3)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	last := a.day.AddDate(0, 0, 3).Format(time.DateOnly)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	r := db.HcmRevision.Query().Where(hcmrevision.ID(cut.RevisionID)).OnlyX(ctx)
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(r.ID)).OnlyX(ctx)
	// 临近截止后取得新收权回执。
	db.HcmTenantGuard.Intercept(exitClock51(e.DueAt.Add(time.Minute)))
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: task, at: e.DueAt.Add(time.Minute)})
	a.ready = object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": "1", "version": fmt.Sprint(r.Version), "generation": 0, "executionVersion": fmt.Sprint(e.Version)}
	approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	if db.HcmPerFollowup.Query().CountX(ctx) != 7 || db.HcmPerHandoff.Query().CountX(ctx) != 7 || db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef == nil {
		t.Fatal("新确认未生效或重复发交接")
	}
}

// TestPER0053OtherPending 他司已送审阻止恢复现行在职，不能阻挡与现卡无关的纯历史补回。
func TestPER0053OtherPending(t *testing.T) {
	a, done := restoredEnv53(t, -3)
	a.otherEntry53(t)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
	a.reader.call(t, approvalPath+"preview", correction53(done, a.day.AddDate(0, 0, 1).Format(time.DateOnly)), 200)
}

// otherEntry53 在同一事务登记独立的他司送审。
func (a *closing0017) otherEntry53(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	db := tx.Client()
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("entry")).OnlyX(ctx)
	c := db.HcmCase.Create().SetTenantID(1).SetBookID(r.BookID).SetCompanyKey("co2").SetBusinessCode("PER").SetObjectKey("other-entry").SaveX(ctx)
	v := db.HcmRevision.Create().SetTenantID(1).SetCaseID(c.ID).SetBookID(c.BookID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetFormKey("entry").SetFormVersion("v1").SetBusinessDate(a.day).SetPayload(r.Payload).SetSnapshot(r.Snapshot).
		SetApprovalState("APPROVED").SetSubmittedAt(time.Now()).SetSubmitterBindingID(r.OwnerBindingID).SetAcceptNo("other-approved").SetFlowRuleID(*r.FlowRuleID).SaveX(ctx)
	// 另一家公司已批准但未到岗的申请。
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(c.BookID).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(v.ID).
		SetKind("ENTRY").SetSubjectKey(p.PersonKey).SetPersonID(p.ID).SetCompanyKey("co2").SetOrgID(4001).SetOwnerMember(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetStage("APPROVED").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest("frozen").SetForm([]byte("{}")).ExecX(ctx)
	ensure(t, tx.Commit())
}
