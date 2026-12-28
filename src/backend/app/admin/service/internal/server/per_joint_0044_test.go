// 第七批联合验收，从正式入职到同一工作的晋级与跨店预约。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// TestPER0044FormalReservation 两个草稿各先送一次，只有先送者可预约。
func TestPER0044FormalReservation(t *testing.T) {
	t.Run("晋级先送", func(t *testing.T) { reservation44(t, true) })
	t.Run("跨店先送", func(t *testing.T) { reservation44(t, false) })
}

// reservationCatalog44 给晋级与接收单独的资格。
func reservationCatalog44(items []object) []object {
	rows := receptionItems15(moveCatalog44(items), "transfer")
	return moveCatalogAdd(rows, rows[0]["objects"].([]object), "promote", termWrite44())
}

// reservationSetup44 给接收店发布独立岗位、责任和编制，两店分别授权。
func reservationSetup44(t *testing.T) *formalMove7 {
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, reservationCatalog44)
	a.crossShop44(t)
	return a
}

// crossShop44 送审前分别发布两店的受理和执行资格。
func (a *formalMove7) crossShop44(t *testing.T) {
	t.Helper()
	a.post7(t, 4002, true)
	duty := dutyBody44("co1")
	duty["group"], duty["worksite"] = "pay3", "S2"
	a.publish7(t, 4002, "DUTY", duty)
	a.publish7(t, 4002, "PAYROLL", object{"group": "pay3", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	a.term7(t, "promote")
	for _, store := range []string{"a", "b"} {
		a.grant7(t, a.reader, "transfer", store)
		a.grant7(t, a.checker, "transfer_approve", store)
		a.grant7(t, a.officer, "transfer_execute", store)
	}
	a.grant7(t, a.checker, "transfer_receive", "b")
	a.rule7(t, "transfer", "m2")
}

// reservation44 从待接收到终审预约都不放行第二单。
func reservation44(t *testing.T, gradeFirst bool) {
	a := reservationSetup44(t)
	a.advance7(t, 1)
	first, other := a.reservationDrafts44(t)
	if gradeFirst {
		first, other = other, first
	}
	// 先送者占住待接收或待终审的工作，终审后仍须拦住另一单。
	sent := approvalConfirm(t, a.reader, approvalAction(first, "SUBMIT"))
	conflict := approvalAction(other, "SUBMIT")
	a.reader.call(t, approvalPath+"preview", conflict, 409)
	if !gradeFirst {
		sent = a.transfer7().receive15(t, sent)
	}
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.reader.call(t, approvalPath+"preview", conflict, 409)
	a.advance7(t, 2)
	a.reservedResult44(t, ready, gradeFirst)
}

// reservationDrafts44 同一工作、同一生效日，两张草稿只在送审时争预约。
func (a *formalMove7) reservationDrafts44(t *testing.T) (object, object) {
	q, g := a.postInput44(), a.action7(2)
	q["effectiveOn"] = a.date7(2)
	q["target"].(object)["payGroup"] = "pay3"
	q["target"].(object)["objectId"], q["target"].(object)["departmentId"] = "b", "4002"
	g["kind"], g["target"] = "GRADE", object{"grade": "rank-3"}
	first := a.reader.call(t, movePath44, q, 200)
	other := a.reader.call(t, movePath44, g, 200)
	return first, other
}

// reservedResult44 晋级只写职级，跨店在确认前变更接收部门时整笔拒绝。
func (a *formalMove7) reservedResult44(t *testing.T, ready object, gradeFirst bool) {
	old := a.segment7("PRIMARY")
	seat := a.seat44(t, old.ID)
	dispatch := entryAction(ready, "DISPATCH")
	if gradeFirst {
		if approvalConfirm(t, a.officer, dispatch)["execution"] != "APPLIED" || a.axis7("GRADE").ValueKey != "rank-3" {
			t.Fatal("晋级未按批准职级生效")
		}
	} else {
		a.invalidatePost44(t, dispatch)
	}
	// 两种顺序的原岗和实占均须完整保留。
	main := a.segment7("PRIMARY")
	if main.ID != old.ID || main.ValidUntil != nil || a.seat44(t, old.ID).ID != seat.ID {
		t.Fatal("原岗或占用被切断")
	}
}

// invalidatePost44 预览后部门变更，旧确认必须回滚并保留原预约。
func (a *formalMove7) invalidatePost44(t *testing.T, dispatch object) {
	db, ctx := a.db.Client, a.ctx
	confirm := pendingAction(t, a.officer, dispatch)
	post := db.HcmPerPostVersion.Query().Where(hcmperpostversion.OrgID(4002), hcmperpostversion.QuotaKey("quota2")).OnlyX(ctx)
	db.HcmPerPostVersion.UpdateOne(post).SetDepartmentID(4001).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", confirm, 409)
	if db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(a.job.ID), hcmperterm.Axis("GRADE")).ExistX(ctx) || db.HcmPerSeat.Query().Where(hcmperseat.State("HELD"), hcmperseat.QuotaKey("quota2")).CountX(ctx) != 1 {
		t.Fatal("冲突单生效或丢失预约")
	}
}
