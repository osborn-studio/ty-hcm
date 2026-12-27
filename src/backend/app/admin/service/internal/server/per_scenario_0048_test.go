// PRD P90 两笔独立调入交换先后，在办、预约、结果未知和受阻期间只有先送审的一笔占位。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0048Competing 先建两份独立原件，依次交换谁先提交。
func TestPER0048Competing(t *testing.T) {
	t.Run("先建先交", func(t *testing.T) { competing48(t, false) })
	t.Run("后建先交", func(t *testing.T) { competing48(t, true) })
}

// competing48 读同一目标公司的两份登记，不用覆盖原单的方式改变在办状态。
func competing48(t *testing.T, reverse bool) {
	t.Helper()
	a, officer := arrival48(t)
	first := a.reader.call(t, movePath44, a.paidInput48(t, a.source(t, "co2", a.day), "co2"), 200)
	other := a.reader.call(t, movePath44, a.otherTransfer48(t), 200)
	if reverse {
		first, other = other, first
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id, err := per.RecordID(first["caseId"].(string))
	ensure(t, err)
	winner := db.HcmPerDocket.Query().Where(d.CaseID(id)).OnlyX(ctx)
	// 未送审的另一张草稿不影响真实发号和核准名额。
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, winner.RevisionID), "co2")
	receiving0033(t, a.transferEnv)
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(first, "SUBMIT"))
	a.noSecond48(t, other, winner)
	received := a.receive15(t, sent)
	ready := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	a.noSecond48(t, other, winner)
	a.checkUnknown48(t, officer, ready, other)
}

// otherTransfer48 同一自然人、同一接收公司、不同申请与审批来源。
func (a *transferEnv) otherTransfer48(t *testing.T) object {
	t.Helper()
	dst := a.destination("co2")
	dst["segmentNo"], dst["occupancy"] = "another-segment", "another-seat"
	r := (storeRoute15{"TRANSFER", false}).source(t, a, dst)
	a.policy(t, "APPROVAL", "another-seat", object{"bookId": fmt.Sprint(a.book.ID), "company": "co2", "store": "4002", "sourceKey": r["sourceKey"], "sourceVersion": "1",
		"segmentNo": "another-segment", "arrivalDate": r["effectiveOn"], "quota": "quota2", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	return a.paidInput48(t, r, "co2")
}

// noSecond48 后提交不占位、不领号、不切原工作，另一份的持有量不变。
func (a *transferEnv) noSecond48(t *testing.T, other object, winner *ent.HcmPerDocket) {
	t.Helper()
	a.reader.call(t, approvalPath+"preview", approvalAction(other, "SUBMIT"), 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.transferSlots0033(t, winner, db.HcmPerPerson.Query().OnlyX(ctx))
	if db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(u.State("HELD")).OnlyX(ctx).RevisionID != winner.RevisionID ||
		db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil || db.HcmPerSeat.Query().Where(u.State("USED")).OnlyX(ctx).ValidUntil != nil {
		t.Fatal("争调入留下第二份占位或修改了原雇佣")
	}
}

// checkUnknown48 执行末端失败后经过实际回查进入受阻，两种状态都不释放预约。
func (a *transferEnv) checkUnknown48(t *testing.T, officer *fixture, ready, other object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id, err := per.RecordID(ready["caseId"].(string))
	ensure(t, err)
	winner := db.HcmPerDocket.Query().Where(d.CaseID(id)).OnlyX(ctx)
	fail := failOnboardAudit(a.approvalEnv)
	wait := approvalConfirm(t, officer, entryAction(ready, "DISPATCH"))
	if !fail.Load() || wait["execution"] != "CHECKING" {
		t.Fatal("未进入结果待核")
	}
	// 查明前后都不得把原公司当成已经离职。
	a.noSecond48(t, other, winner)
	blocked := approvalConfirm(t, officer, entryAction(wait, "CHECK"))
	if blocked["execution"] != "BLOCKED" {
		t.Fatal("未进入受阻")
	}
	a.noSecond48(t, other, winner)
}

// TestPER0048SeparateCompanies 同一员工的两份工作可以分别申请本公司的普通转正。
func TestPER0048SeparateCompanies(t *testing.T) {
	a := moveSetup44(t)
	x := &transferEnv{termEnv: a}
	x.parallelJob(t)
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	rule["source"].(object)["sourceKey"] = "row-b"
	a.call(t, termPath+"publish", rule, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	jobs := db.HcmPerEmployment.Query().Order(ent.Asc(j.FieldEmployerKey)).AllX(ctx)
	if len(jobs) != 2 || jobs[0].PersonID != jobs[1].PersonID || jobs[0].EmployerKey == jobs[1].EmployerKey {
		t.Fatal("并行工作样本不成立")
	}
	// 两个业务日都在已生效的第二次到岗之后。
	first := a.independent48(t, jobs[0])
	second := a.independent48(t, jobs[1])
	if first["caseId"] == second["caseId"] || db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).CountX(ctx) != 2 {
		t.Fatal("独立公司普通异动互相阻断")
	}
}

// independent48 不借用第一份雇佣的版本或公司。
func (a *termEnv) independent48(t *testing.T, job *ent.HcmPerEmployment) object {
	t.Helper()
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": job.EmploymentNo, "expectedVersion": fmt.Sprint(job.Version),
		"effectiveOn": a.day.AddDate(0, 0, 1).Format(time.DateOnly), "kind": "PROBATION", "reason": "独立核准试用状态"}
	sent := a.sentMove44(t, q)
	return approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// TestPER0048ActiveTarget 草稿不占接收公司，同人已在乙正式入职后必须拦截调入。
func TestPER0048ActiveTarget(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	a.seedTransferPay48(t, moveVault47(t, a.reader, a.checker).Reader(1, "SALARY", 1))
	installPool0015(t, a.fixture)
	secondOrigin(t, a.approvalEnv, "co2")
	q := a.paidInput48(t, a.source(t, "co2", a.day), "co2")
	draft := a.reader.call(t, movePath44, q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	docket := db.HcmPerDocket.Query().OnlyX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, docket.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	// 先由乙实际入职，再向甲提交原调入单并尝试另建新单。
	a.employeeAtTarget48(t)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	q["requestId"] = rand.Text()
	a.reader.call(t, movePath44, q, 409)
	a.checkTarget48(t)
}

// employeeAtTarget48 乙通过其独立来源号复用同一永久人号。
func (a *transferEnv) employeeAtTarget48(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	r := db.HcmPerPolicy.Query().Where(p.PolicyKeyHasPrefix("entry-")).OnlyX(ctx)
	ensure(t, json.Unmarshal(r.Spec, &spec))
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	entry := freeReady(t, a.approvalEnv, spec, "unit3")
	if approvalConfirm(t, a.reader, entryAction(entry, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("乙公司入职未实际成功")
	}
}

// checkTarget48 两家公司各保留原工作和实占，调入草稿不能额外占号或名额。
func (a *transferEnv) checkTarget48(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	jobs := db.HcmPerEmployment.Query().Order(ent.Asc(j.FieldEmployerKey)).AllX(ctx)
	if len(jobs) != 2 || jobs[0].PersonID != jobs[1].PersonID || jobs[0].EmployerKey != "co1" || jobs[1].EmployerKey != "co2" || jobs[0].ValidUntil != nil || jobs[1].ValidUntil != nil {
		t.Fatal("两公司有效工作不完整")
	}
	if db.HcmPerSeat.Query().Where(u.State("USED"), u.ValidUntilIsNil()).CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(u.State("HELD")).ExistX(ctx) ||
		db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).ExistX(ctx) {
		t.Fatal("已在职仍额外占位")
	}
}
