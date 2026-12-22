// 用离职后复聘、预约冲突和支付回执验证执行边界。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERExitRehire 原始证件及永久号一致，新的用工原件须另行批准。
func TestPERExitRehire(t *testing.T) {
	a := exitSetup(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	raw := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx).Spec
	ensure(t, json.Unmarshal(raw, &spec))
	a.rehireFrom(t, spec)
}

// rehireFrom 两个业务分别独立审批。
func (a *termEnv) rehireFrom(t *testing.T, spec object) {
	t.Helper()
	first := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	if approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("未离职")
	}
	// 复聘必须有新原单和实占。
	row := sourceRow()
	row["personNo"], row["external"] = first.PersonNo, "0008"
	a.approve(t, "row-b", row)
	spec["sourceKey"] = "row-b"
	again := freeReady(t, a.approvalEnv, spec, "unit2")
	got := approvalConfirm(t, a.reader, entryAction(again, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("复聘未生效", got["execution"], got["issue"])
	}
	a.verifyRehire(t, first.PersonNo)
}

// verifyRehire 以新旧实际关系和人员编号回查。
func (a *termEnv) verifyRehire(t *testing.T, number string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.ValidUntilIsNil()).OnlyX(ctx)
	if job.PersonID != p.ID || job.EmploymentNo == a.job || number != p.PersonNo || db.HcmPerEmployment.Query().CountX(ctx) != 2 {
		t.Fatal("复用了雇佣或另立人号")
	}
	if db.HcmPerSegment.Query().CountX(ctx) != 2 || db.HcmPerSeat.Query().CountX(ctx) != 2 {
		t.Fatal("漏建新任职或占用")
	}
}

// TestPERExitPending 在办异动未解除前不能受理离职送审。
func TestPERExitPending(t *testing.T) {
	a := exitSetup(t)
	a.publishTerms(t)
	a.termApproved(t, a.termSource(t, "GRADE", "G3", 1))
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	row := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	a.reader.call(t, approvalPath+"preview", approvalAction(row, "SUBMIT"), 409)
	if a.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).ValidUntil != nil {
		t.Fatal("已有预约却提前截止")
	}
}

// exitPayment 单发与补差使用同一原项目，余额待核，未发生的争议有不适用依据。
func exitPayment() []object {
	rows := exitList()
	rows[2]["state"], rows[4]["state"] = "CHECKING", "NOT_APPLICABLE"
	paid := object{"kind": "PAID", "item": "settle-1", "period": "2026-12", "owner": "pay", "state": "CONFIRMED", "proof": "source-paid", "receipt": "paid-1"}
	extra := object{"kind": "ADJUST", "item": "settle-1", "period": "2026-12", "owner": "pay", "state": "CHECKING", "proof": "source-extra", "prior": 8}
	return append(rows, paid, extra)
}

// TestPERExitReceipts 不核清外部结果，不重发，不重复交接。
func TestPERExitReceipts(t *testing.T) {
	a := exitSetup(t)
	bad := exitPayment()
	bad[8]["period"] = "2026-11"
	a.reader.call(t, exitPath+"create", a.exitSource(t, bad), 409)
	// 在同一确认上重放，再按真实主键回查。
	out := a.exitApproved(t, a.exitSource(t, exitPayment()))
	q := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	if got["execution"] != "APPLIED" || len(got["exitItems"].([]any)) != 9 {
		t.Fatal("交接不全")
	}
	a.reader.call(t, approvalPath+"change", q, 200)
	a.verifyPayment(t)
}

// verifyPayment 原件和补差在数据库中也须保持唯一的前后关系。
func (a *termEnv) verifyPayment(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	paid := db.HcmPerHandoff.Query().Where(hcmperhandoff.Kind("PAID")).OnlyX(ctx)
	extra := db.HcmPerHandoff.Query().Where(hcmperhandoff.Kind("ADJUST")).OnlyX(ctx)
	if extra.PriorID == nil || *extra.PriorID != paid.ID || paid.ReceiptRef == nil || *paid.ReceiptRef != "paid-1" || extra.State != "CHECKING" || extra.ReceiptRef != nil {
		t.Fatal("单发关联或待核状态丢失")
	}
	if db.HcmPerHandoff.Query().CountX(ctx) != 8 {
		t.Fatal("重复交接或不适用误投递")
	}
}

// TestPERExitWrongDay 不能把批准末日替换成申请人的另一天。
func TestPERExitWrongDay(t *testing.T) {
	a := exitSetup(t)
	q := a.exitSource(t, exitList())
	q["lastDay"] = a.day.Format(time.DateOnly)
	a.reader.call(t, exitPath+"create", q, 409)
	q["lastDay"] = "2026-02-29"
	a.reader.call(t, exitPath+"create", q, 400)
}
