// 纯待遇、晋级、未来预约、锁定历史和下游重放通过真实原单验证。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// termCase 准备独立批准的异动规则与有效期间核对。
func termCase(t *testing.T) *termEnv {
	t.Helper()
	a := termsSetup(t)
	a.publishTerms(t)
	a.allowPeriod(t, "", "")
	return a
}

// TestPERTermsGrade 只有职级引用变化，试用和岗位占用保持不变。
func TestPERTermsGrade(t *testing.T) {
	a := termCase(t)
	out := a.termApproved(t, a.termSource(t, "GRADE", "rank-02", 0))
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" || got["termValue"] != "rank-02" {
		t.Fatal("晋级未生效")
	}
	a.checkCounts(t, 2, 0)
	a.statusAt(t, 0, "PROBATION")
	// 核对真实写入的属性行。
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerTerm.Query().Where(hcmperterm.Axis("GRADE")).OnlyX(ctx)
	if row.ValueKey != "rank-02" || !row.ValidFrom.Equal(a.day) {
		t.Fatal("职级来源或起点错误")
	}
}

// TestPERTermsPendingPay 只有独立授权可调薪，未核准正式待遇时只建交接。
func TestPERTermsPendingPay(t *testing.T) {
	a := termCase(t)
	q := a.termSource(t, "PAY_BASIS", "", 0)
	a.reader.call(t, termPath+"create", q, 403)
	perDirect(t, a.fixture, a.userID, "pay_change")
	out := a.termApproved(t, q)
	req := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, req)
	if got["execution"] != "APPLIED" || got["handoffId"] == nil || got["handoffId"] == "" {
		t.Fatal("未建立交接")
	}
	// 重建应用后，原号只回读已建立的待投递交接。
	restartPersonnel(t, a.reader)
	again := a.reader.call(t, approvalPath+"change", req, 200)
	row := a.db.Client.HcmPerHandoff.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if row.State != "PENDING" || row.ReceiptRef != nil || again["handoffId"] != row.InstructionKey || again["handoffId"] != got["handoffId"] {
		t.Fatal("重复交接或伪造下游已确认")
	}
	a.checkCounts(t, 1, 1)
}

// TestPERTermsPayProof 只有正式待遇批准可新增版本引用。
func TestPERTermsPayProof(t *testing.T) {
	a := termCase(t)
	perDirect(t, a.fixture, a.userID, "pay_change")
	out := a.termApproved(t, a.termSource(t, "PAY_BASIS", "basis-002", 0))
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" || got["termValue"] != "basis-002" {
		t.Fatal("核准引用未落库")
	}
	// 核对真实写入的属性行。
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerTerm.Query().Where(hcmperterm.Axis("PAY_BASIS")).OnlyX(ctx)
	if row.ValueKey != "basis-002" || row.ProofRef != "verified-pay-2" {
		t.Fatal("采用了其他依据")
	}
	a.checkCounts(t, 2, 1)
}

// TestPERTermsFuture 已批准预约在到期前不可派发，也不能另送覆盖。
func TestPERTermsFuture(t *testing.T) {
	a := termCase(t)
	saved := a.reader.call(t, termPath+"create", a.termSource(t, "STATUS", "REGULAR", 0), 200)
	out := a.termApproved(t, a.termSource(t, "STATUS", "REGULAR", 1))
	a.reader.call(t, approvalPath+"preview", entryAction(out, "DISPATCH"), 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(saved, "SUBMIT"), 409)
	a.statusAt(t, 0, "PROBATION")
	a.checkCounts(t, 1, 0)
}

// TestPERTermsClosed 已锁期和后续调整禁止追溯覆盖。
func TestPERTermsClosed(t *testing.T) {
	for _, locked := range []bool{true, false} {
		a := termsSetup(t)
		a.publishTerms(t)
		if locked {
			a.allowPeriod(t, a.day.Format(time.DateOnly), "")
		} else {
			a.allowPeriod(t, "", a.day.AddDate(0, 0, 1).Format(time.DateOnly))
		}
		q := a.termSource(t, "GRADE", "rank-3", 0)
		a.reader.call(t, termPath+"create", q, 409)
		a.checkCounts(t, 1, 0)
	}
}
