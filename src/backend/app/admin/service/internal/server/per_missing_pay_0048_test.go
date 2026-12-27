// 真实原单未核实原待遇时，换组及跨公司调入都不得进入待提交。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0048MissingPay 缺少原待遇和目标政策时不能推断为沿用旧金额。
func TestPER0048MissingPay(t *testing.T) {
	for _, company := range []string{"co1", "co2"} {
		t.Run(company, func(t *testing.T) {
			a := transferSetup(t, true)
			a.allowPeriod(t, "", "")
			moveVault47(t, a.reader)
			seedMatrix12(t, a.approvalEnv, "co2")
			installPool0015(t, a.fixture)
			a.destinationPay48(t, company)
			q := a.paidInput48(t, a.destination(company), company)
			a.reader.call(t, movePath44, q, 409)
			a.unchangedPay48(t)
		})
	}
}

// unchangedPay48 拒绝时保留唯一的原工作、主职及其原实占。
func (a *transferEnv) unchangedPay48(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerPay.Query().ExistX(ctx) || db.HcmPerHandoff.Query().ExistX(ctx) || db.HcmPerDocket.Query().ExistX(ctx) ||
		db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerExclusion.Query().ExistX(ctx) {
		t.Fatal("缺待遇的单据留下办理或交接记录")
	}
	// 不能在原雇佣和原岗留下结束日期。
	if db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil || db.HcmPerSegment.Query().OnlyX(ctx).ValidUntil != nil ||
		db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("原工作或岗位实占改变")
	}
}

// seedTransferPay48 按同一受控设施封存原工资，两家公司的接收组合分别核准。
func (a *transferEnv) seedTransferPay48(t *testing.T, vault *per.Envelope) {
	t.Helper()
	s := &salary47{termEnv: a.termEnv, vault: vault}
	s.seedPay47(t, "MONTH", []int64{4001})
	// 同店换组与跨店换组共用甲公司的核准组合。
	a.destinationPay48(t, "co1")
	a.destinationPay48(t, "co2")
}

// destinationPay48 两家公司接收组合分别核准，不借原工作工资组。
func (a *transferEnv) destinationPay48(t *testing.T, company string) {
	t.Helper()
	s := &salary47{termEnv: a.termEnv}
	spec := object{"group": "pay2", "payor": company, "unit": "MONTH", "currency": "CNY", "responsibilityVersion": 1}
	s.publication11(t, "APPROVAL", "PAYROLL", spec)
	spec["companyKey"], spec["orgScope"] = company, []int64{4001, 4002}
	s.approvedPayroll47(t, company+"-move-pay", spec, a.day)
}

// paidInput48 只有换组和跨公司才显式提交新的核算组合。
func (a *transferEnv) paidInput48(t *testing.T, target object, company string) object {
	t.Helper()
	q := a.transferInput48(t, target)
	q["payPolicyKey"] = company + "-move-pay"
	return q
}
