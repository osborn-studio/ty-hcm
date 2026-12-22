// 验证真实多雇佣、先后两次晋级、撤权和事务末端失败。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERTermsTwoJobs 同一人两份有效雇佣，转正仅针对获批的那一份。
func TestPERTermsTwoJobs(t *testing.T) {
	a := termCase(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 复用合成身份和已批准的首职记录，另行送审第二雇主。
	var spec object
	raw := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx).Spec
	ensure(t, json.Unmarshal(raw, &spec))
	secondOrigin(t, a.approvalEnv, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	other := freeReady(t, a.approvalEnv, spec, "unit2")
	if approvalConfirm(t, a.reader, entryAction(other, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("第二份雇佣未生效")
	}
	// 同店同人，另一份雇佣仍应保持原试用。
	out := a.termApproved(t, a.termSource(t, "STATUS", "REGULAR", 0))
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	a.statusAt(t, 0, "REGULAR")
	checkTrialJob(t, a)
}

// checkTrialJob 用另一雇佣的实际主键检查其唯一状态行。
func checkTrialJob(t *testing.T, a *termEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyIDX(ctx)
	row := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(id)).OnlyX(ctx)
	if row.ValidUntil != nil || row.ValueKey != "PROBATION" || db.HcmPerPerson.Query().CountX(ctx) != 1 {
		t.Fatal("误改另一雇佣")
	}
}

// TestPERTermsNextGrade 两份各自批准的晋级单应能依次接续，不属于对原单的更正。
func TestPERTermsNextGrade(t *testing.T) {
	a := termCase(t)
	for i, rank := range []string{"rank-01", "rank-02"} {
		out := a.termApproved(t, a.termSource(t, "GRADE", rank, i-1))
		if approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))["execution"] != "APPLIED" {
			t.Fatal("晋级未生效", rank)
		}
	}
	a.checkCounts(t, 3, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 两个版本以新版本的第一天衔接。
	old := db.HcmPerTerm.Query().Where(hcmperterm.ValueKey("rank-01")).OnlyX(ctx)
	next := db.HcmPerTerm.Query().Where(hcmperterm.ValueKey("rank-02")).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(next.ValidFrom) || !next.ValidFrom.Equal(a.day) || next.ValidUntil != nil {
		t.Fatal("职级接续不连续")
	}
}

// TestPERTermsAudit 回执审计异常时，正式待遇和交接都应回滚。
func TestPERTermsAudit(t *testing.T) {
	a := termCase(t)
	perDirect(t, a.fixture, a.userID, "pay_change")
	out := a.termApproved(t, a.termSource(t, "PAY_BASIS", "basis-42", 0))
	failed := failOnboardAudit(a.approvalEnv)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if !failed.Load() || got["execution"] != "CHECKING" || (got["handoffId"] != nil && got["handoffId"] != "") {
		t.Fatalf("审计故障=%v 状态=%v 交接号=%#v", failed.Load(), got["execution"], got["handoffId"])
	}
	a.checkCounts(t, 1, 0)
	// 在新服务回查未生效，不得重发。
	restartPersonnel(t, a.reader)
	checked := approvalConfirm(t, a.reader, entryAction(got, "CHECK"))
	if checked["execution"] != "BLOCKED" || checked["issue"] != "FLOW_NOT_APPLIED" {
		t.Fatal("回查未核实原结果")
	}
	a.checkCounts(t, 1, 0)
}

// TestPERTermsExpired 批准之后锁期依据已失效，不能沿用旧结论。
func TestPERTermsExpired(t *testing.T) {
	a := termCase(t)
	out := a.termApproved(t, a.termSource(t, "STATUS", "REGULAR", 0))
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerPolicy.Update().Where(hcmperpolicy.PolicyKey("term-period-" + a.job)).SetValidUntil(a.day).ExecX(ctx)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "BLOCKED" || got["issue"] != "PER_FROZEN" {
		t.Fatal("未阻断过期依据", got["execution"], got["issue"])
	}
	a.statusAt(t, 0, "PROBATION")
	a.checkCounts(t, 1, 0)
}

// TestPERTermsRevoked 调薪获批后撤销独立权限，原申请和预览不能继续派发。
func TestPERTermsRevoked(t *testing.T) {
	a := termCase(t)
	grant := perDirect(t, a.fixture, a.userID, "pay_change")
	q := a.termSource(t, "PAY_BASIS", "basis-42", 0)
	out := a.termApproved(t, q)
	cmd := entryAction(out, "DISPATCH")
	preview := a.reader.call(t, approvalPath+"preview", cmd, 200)
	// 确认前收回原记录。
	revoke := directRequest(t, a.fixture, a.userID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	cmd["proof"], cmd["requestId"] = preview["proof"], "revoke-pay-42"
	a.reader.call(t, approvalPath+"change", cmd, 403)
	a.reader.call(t, termPath+"create", q, 403)
	a.checkCounts(t, 1, 0)
}
