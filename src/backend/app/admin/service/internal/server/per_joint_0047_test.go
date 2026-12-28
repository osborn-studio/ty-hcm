// 同岗换组同时变更单位及币种，恢复时仍须重核原批准人。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0047FormalGroupRestore 从首薪和空库正式换组单核对收回与重新授予调薪资格的全过程。
func TestPER0047FormalGroupRestore(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{})
	a.transferRule47(t)
	a.grant7(t, a.reader, "pay_change", "a")
	a.grant7(t, a.checker, "pay_approve", "a")
	g := a.foreignGroup47(t)
	a.advance7(t, 1)
	q := g.input47()
	a.reader.call(t, movePath44, q, 400)
	q["amount"] = "12947.58"
	sent := a.send7(t, movePath44, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.restoreGroup47(t, g, ready)
	// 同时核对计薪政策、实际金额、原岗实占及期间轴。
	next := a.pay7()
	if next.PolicyID != g.policy || next.AmountID == g.old.AmountID || next.UnitKey != "HOUR" || next.Currency != "USD" || next.PayGroup != "pay3" {
		t.Fatal("单位、币种、金额未同时变更")
	}
	g.resultAxis47(t, next)
	g.resultSeat47(t, next)
	a.amount47(t, next.AmountID)
}

// foreignGroup47 原责任和新责任分别双核，同一岗位共用原编制。
func (a *formalMove7) foreignGroup47(t *testing.T) *switchGroup47 {
	g := &switchGroup47{formal0037: a.formal0037, job: a.job, day: a.entry.AddDate(0, 0, 1), prior: a.segment7("PRIMARY"), old: a.pay7()}
	g.seat = a.seat44(t, g.prior.ID)
	d := dutyBody44("co1")
	d["group"], d["currency"] = "pay3", "USD"
	r := a.publication11(t, "APPROVAL", "DUTY", d)
	r.Draft.Key, r.Draft.From = "duty-group-usd", a.date7(1)
	a.confirmDraft11(t, a.maker, a.checkerHR, r)
	// 新组合单独生效，原组期间不变。
	pay := object{"group": "pay3", "payor": "co1", "currency": "USD", "unit": "HOUR", "responsibilityVersion": 1}
	p := a.publication11(t, "APPROVAL", "PAYROLL", pay)
	p.Draft.Key, p.Draft.From = "pay-group-usd", a.date7(1)
	g.policy = a.confirmDraft11(t, a.maker, a.checkerHR, p)
	return g
}

// restoreGroup47 失权后旧预览失效；重新授权后恢复仅回到待生效，重试只落一次。
func (a *formalMove7) restoreGroup47(t *testing.T, g *switchGroup47, ready object) {
	old := pendingAction(t, a.officer, entryAction(ready, "DISPATCH"))
	a.revoke7(t, a.checker, "pay_approve", "a")
	a.officer.call(t, approvalPath+"change", old, 409)
	blocked := approvalConfirm(t, a.officer, entryAction(ready, "BLOCK"))
	a.officer.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 409)
	if blocked["execution"] != "BLOCKED" || a.pay7().ID != g.old.ID || a.segment7("PRIMARY").ID != g.prior.ID {
		t.Fatal("失权后仍然换组")
	}
	// 只有原批准人恢复专项权限后才能续办。
	a.grant7(t, a.checker, "pay_approve", "a")
	restored := approvalConfirm(t, a.officer, entryAction(blocked, "RESTORE"))
	if restored["execution"] != "READY" || a.pay7().ID != g.old.ID {
		t.Fatal("恢复直接写入新待遇")
	}
	dispatch := entryAction(restored, "DISPATCH")
	if approvalConfirm(t, a.officer, dispatch)["execution"] != "APPLIED" || a.officer.call(t, approvalPath+"change", dispatch, 200)["execution"] != "APPLIED" {
		t.Fatal("恢复后执行或重放失败")
	}
}

// amount47 按同一工作新待遇的密文回读批准金额。
func (a *formalMove7) amount47(t *testing.T, id int64) {
	r := a.db.Client.HcmPerSecret.GetX(a.ctx, id)
	raw, err := a.keys.Reader(1, "SALARY", r.KeyVersion).Open(per.SecretRef{Tenant: 1, UID: r.UID, Item: "SALARY", Version: r.KeyVersion}, *r.Cipher)
	defer clear(raw)
	if err != nil || string(raw) != "12947.58" {
		t.Fatal("新待遇未使用同单核准金额")
	}
}
