// 调薪验收沿用正式到岗首薪，不调用历史合成工资或旧核准入口。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0047FormalPay 到岗后隔日调薪，审批只能查看本单前后金额，执行后原待遇可回查。
func TestPER0047FormalPay(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "pay_change")
	old := a.pay7()
	if !old.ValidFrom.Equal(a.entry) || a.axis7("PAY_BASIS").ValueKey != fmt.Sprint(old.ID) {
		t.Fatal("到岗未形成首笔待遇")
	}
	a.advance7(t, 1)
	q := a.action7(1)
	q["kind"], q["amount"] = "PAY", "12947.58"
	sent := a.send7(t, movePath44, q)
	// 执行人没有读取金额的权限，审批人能看到入职确定的原工资。
	view := object{"caseId": sent["caseId"], "requestId": rand.Text()}
	a.officer.call(t, payView47, view, 403)
	view["requestId"] = rand.Text()
	r := a.checker.call(t, payView47, view, 200)
	if r["before"] != "6300.00" || r["after"] != "12947.58" || r["unit"] != "MONTH" || r["currency"] != "CNY" || a.pay7().ID != old.ID {
		t.Fatal("到岗待遇与在办金额不符")
	}
	a.apply7(t, sent)
	a.salary7(t, old)
}

// pay7 本次入职人员的唯一当前待遇。
func (a *formalMove7) pay7() *ent.HcmPerPay {
	return a.db.Client.HcmPerPay.Query().Where(p.EmploymentID(a.job.ID), p.ValidUntilIsNil(), p.ReplacedByIsNil()).OnlyX(a.ctx)
}

// salary7 新薪资与待遇轴同日起效，原薪资和工资组按批准版本保留。
func (a *formalMove7) salary7(t *testing.T, before *ent.HcmPerPay) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	old := db.HcmPerPay.GetX(ctx, before.ID)
	next, axis := a.pay7(), a.axis7("PAY_BASIS")
	if old.ValidUntil == nil || old.ValidUntil.Format(time.DateOnly) != a.date7(1) || !next.ValidFrom.Equal(*old.ValidUntil) || !axis.ValidFrom.Equal(next.ValidFrom) || axis.ValueKey != fmt.Sprint(next.ID) || axis.RevisionID != next.RevisionID {
		t.Fatal("待遇期间或依据未与实际发薪金额接续")
	}
	if next.AmountID == old.AmountID || next.PolicyID != old.PolicyID || next.PayGroup != old.PayGroup || db.HcmPerPay.Query().Where(p.EmploymentID(a.job.ID)).CountX(ctx) != 2 {
		t.Fatal("原工资组被替换或重复落薪")
	}
	// 使用入职时同一企业密钥复核实际金额，禁止只看申请值。
	r := db.HcmPerSecret.GetX(ctx, next.AmountID)
	raw, err := a.keys.Reader(1, "SALARY", r.KeyVersion).Open(per.SecretRef{Tenant: 1, UID: r.UID, Item: "SALARY", Version: r.KeyVersion}, *r.Cipher)
	if err != nil || string(raw) != "12947.58" {
		t.Fatal("实际工资与核准金额不一致")
	}
}
