// 使用正式工作、两版主号、逐项批准和真实工资组合测试月度来源，不登记任何金额原文。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/pkg/entgo/viewer"
)

// storedMonth65 复用 0061 真实归并工作，实际主号在元旦切换，月中只改工资版。
func storedMonth65(t *testing.T) (context.Context, *ent.Client, PayrollMonth) {
	t.Helper()
	ctx, db, _ := employment61(t)
	terms := PayTerms{Group: "组", Payor: "company", Currency: "CNY", Unit: "月"}
	span := perroll.Window{From: "2026-01-01"}
	post := monthPost(span, terms)
	post.ID, post.Job, post.Number, post.Share = 1, 31, "segment", "share"
	post.Books = []perroll.Book{{ID: 8, Period: span}}
	p := PayrollMonth{Tenant: 1, Book: 8, Month: "2027-01", Zone: "Asia/Shanghai", Job: 31, Employment: "0009", Period: span, Posts: []PayPost{post}}
	// 已生效原件及双人核准工资组均来自本次隔离库。
	payrollApproval65(ctx, db)
	payrollPolicy65(ctx, db, 8, 81)
	payrollRates65(ctx, db)
	return ctx, db, p
}

// payrollApproval65 只装入实际批准和生效依据，预检不能把草稿当成有效。
func payrollApproval65(ctx context.Context, db *ent.Client) {
	db.HcmRevision.Create().SetID(4).SetTenantID(1).SetBookID(8).SetCaseID(5).SetRevisionNo(1).SetOwnerMemberID(1).SetOwnerBindingID(1).
		SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).SetApprovalState("APPROVED").SetVersion(3).ExecX(ctx)
	db.HcmPerEffect.Create().SetTenantID(1).SetBookID(8).SetRevisionID(4).SetSourceSystem("TEST").SetSourceKind("ENTRY").
		SetSourceKey("work").SetSourceVersion("1").SetDigest(orgDigest("effect")).SetExecutionID(4).SetResultRef("effect").SetAppliedAt(time.Now()).ExecX(ctx)
	for _, id := range []int64{1, 2} {
		db.HcmPersonBinding.Create().SetID(id).SetUserID(id).SetPersonKey(fmt.Sprint("member", id)).SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	}
}

// payrollPolicy65 工资组合从各自账套的已核准业务政策恢复，原工作行不自带单位。
func payrollPolicy65(ctx context.Context, db *ent.Client, book, id int64) {
	spec := map[string]any{"schemaVersion": 1, "subtype": "PAYROLL", "companyKey": "company", "bookScope": []int64{book}, "orgScope": []int64{11}, "zone": "Asia/Shanghai",
		"business": "PER", "basis": "合成核准", "group": "组", "payor": "company", "unit": "月", "currency": "CNY", "responsibilityVersion": 1}
	raw, _ := json.Marshal(spec)
	db.HcmPerPolicy.Create().SetID(id).SetTenantID(1).SetValidFrom(payrollTime("2026-01-01")).SetKind("APPROVAL").SetPolicyKey(fmt.Sprint("组合", book)).SetRevisionNo(1).
		SetSpec(raw).SetApprovalRef("approved").SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).SetState("CONFIRMED").SetMakerBindingID(1).SetCheckerBindingID(2).SetDecisionAt(time.Now()).ExecX(ctx)
}

// payrollRates65 待遇金额只保留引用。工作状态、用工关系和待遇依据各有独立实际行。
func payrollRates65(ctx context.Context, db *ent.Client) {
	term := func(axis, value string) *ent.HcmPerTermCreate {
		return db.HcmPerTerm.Create().SetTenantID(1).SetEmploymentID(31).SetOriginBookID(8).SetRevisionID(4).SetAxis(axis).SetValueKey(value).SetProofRef("proof").SetValidFrom(payrollTime("2026-01-01"))
	}
	change := payrollTime("2027-01-14")
	db.HcmPerTerm.CreateBulk(term("STATUS", "正式"), term("RELATION", "LABOR"), term("PAY_BASIS", "9007199254740993").SetValidUntil(change),
		term("PAY_BASIS", "9007199254740994").SetValidFrom(change)).ExecX(ctx)
	// 寒暑时或服务器本地时区不能改变日期交界。
	pay := func(id int64) *ent.HcmPerPayCreate {
		return db.HcmPerPay.Create().SetID(id).SetTenantID(1).SetEmploymentID(31).SetOriginBookID(8).SetRevisionID(4).SetPayGroup("组").
			SetCurrency("CNY").SetUnitKey("月").SetPolicyID(81).SetAmountID(id - 100)
	}
	db.HcmPerPay.CreateBulk(pay(9007199254740993).SetValidFrom(payrollTime("2026-01-01")).SetValidUntil(change), pay(9007199254740994).SetValidFrom(change)).ExecX(ctx)
}

// TestPER0065StoredAxes 先读取主库再切片，输入伪造的旧号和金额行均不参与计算。
func TestPER0065StoredAxes(t *testing.T) {
	ctx, db, p := storedMonth65(t)
	p.Axes, p.Rates = monthWork().Axes, monthWork().Rates
	got, err := p.StoredAxes(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := got.Preview()
	if err != nil || len(rows) != 2 {
		t.Fatal("未按调薪切段", err)
	}
	if rows[0].Staff != "0007" || rows[1].Staff != "0007" || rows[0].Period.Until != "2027-01-14" || rows[1].PayID != 9007199254740994 {
		t.Fatal("切片未绑定正式工作")
	}
	// 实际引用必须来自本月工作主号与逐项批准的原件。
	if payObject(rows[0].Sources, "STAFF") != "0007" || rows[0].Digest == rows[1].Digest {
		t.Fatal("依据未更新")
	}
}

// TestPER0065StoredDenied 针对错组、重复核准者及原单失效，不能用事先投影填回原值。
func TestPER0065StoredDenied(t *testing.T) {
	ctx, db, p := storedMonth65(t)
	reject := func() {
		t.Helper()
		if _, err := p.StoredAxes(ctx, db); err == nil {
			t.Fatal("使用了失效依据")
		}
	}
	db.HcmPerPay.UpdateOneID(9007199254740993).SetPayGroup("其他").ExecX(ctx)
	reject()
	db.HcmPerPay.UpdateOneID(9007199254740993).SetPayGroup("组").ExecX(ctx)
	db.HcmPerPolicy.UpdateOneID(81).SetCheckerBindingID(1).ExecX(ctx)
	reject()
	// 即使工资组已恢复，失效原单也不能签发。
	db.HcmPerPolicy.UpdateOneID(81).SetCheckerBindingID(2).ExecX(ctx)
	db.HcmRevision.UpdateOneID(4).SetApprovalState("VOID").ExecX(ctx)
	reject()
}

// TestPER0065StoredBookChange 两本账只核本账的天数，实际政策也仅覆盖各自的责任账套。
func TestPER0065StoredBookChange(t *testing.T) {
	ctx, db, p := storedMonth65(t)
	payrollPolicy65(ctx, db, 9, 82)
	db.HcmPerPay.UpdateOneID(9007199254740994).SetPolicyID(82).ExecX(ctx)
	p.Posts[0].Books[0].Period.Until = "2027-01-14"
	p.Posts[0].Books = append(p.Posts[0].Books, perroll.Book{ID: 9, Period: perroll.Window{From: "2027-01-14"}})
	// 两次请求均先从库内还原工资批准件，再检验各自切片。
	days := map[string]int{}
	countPayrollDays(t, p.storedBook65(t, db, "2027-01-01", "2027-01-14"), days)
	p.Book = 9
	countPayrollDays(t, p.storedBook65(t, db, "2027-01-14", "2027-02-01"), days)
	if len(days) != 31 {
		t.Fatal("月内责任缺日")
	}
	for day, n := range days {
		if n != 1 {
			t.Fatal("重复计薪", day)
		}
	}
	p.rejectWrongBook65(t, db)
}

// storedBook65 每份签发只应覆盖该账套的精确半开区间。
func (p PayrollMonth) storedBook65(t *testing.T, db *ent.Client, from, until string) []PaySlice {
	t.Helper()
	m, err := p.StoredAxes(viewer.NewSystemViewerContext(t.Context()), db)
	if err != nil {
		t.Fatal("分账政策读取失败", p.Book, err)
	}
	rows, err := m.Preview()
	if err != nil || len(rows) != 1 || rows[0].Period != (perroll.Window{From: from, Until: until}) {
		t.Fatal("账套承担期间不符", p.Book, err)
	}
	return rows
}

// rejectWrongBook65 跨账套不得沿用只对原主账有效的政策，即使两者工资组完全相同。
func (p PayrollMonth) rejectWrongBook65(t *testing.T, db *ent.Client) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPay.UpdateOneID(9007199254740994).SetPolicyID(81).ExecX(ctx)
	if _, err := p.StoredAxes(ctx, db); err == nil {
		t.Fatal("使用了前账专属政策")
	}
}
