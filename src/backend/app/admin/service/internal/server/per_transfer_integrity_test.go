// 核对同人多份用工、跨雇主原子转移和接收失败回查。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERTransferCompanies 转出方结束、接收方另建，另一并行关系不受影响。
func TestPERTransferCompanies(t *testing.T) {
	a := transferSetup(t, true)
	a.parallelJob(t)
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co2", a.day)
	cmd := entryAction(out, "DISPATCH")
	// 核准单只允许在实际生效后产生接收关系。
	got := approvalConfirm(t, a.reader, cmd)
	if got["execution"] != "APPLIED" {
		t.Fatal("跨雇主未生效", got["execution"])
	}
	restartPersonnel(t, a.reader)
	again := a.reader.call(t, approvalPath+"change", cmd, 200)
	if got["receivingEmploymentNo"] != again["receivingEmploymentNo"] {
		t.Fatal("重放产生不同关系")
	}
	a.checkCompanies(t, got)
}

// parallelJob 第三雇主有独立实占，复用真实人员。
func (a *transferEnv) parallelJob(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	row := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx)
	ensure(t, json.Unmarshal(row.Spec, &spec))
	secondOrigin(t, a.approvalEnv, "co3")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co3", "row-b", "co3", "co3"
	other := freeReady(t, a.approvalEnv, spec, "unit3")
	if approvalConfirm(t, a.reader, entryAction(other, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("并行关系建立失败")
	}
}

// checkCompanies 原人不变，原关系和工号截止，第三雇主继续。
func (a *transferEnv) checkCompanies(t *testing.T, got object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co1")).OnlyX(ctx)
	next := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(ctx)
	other := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co3")).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(a.day) || old.ExitRef == nil || !next.ValidFrom.Equal(a.day) || next.EmploymentNo != got["receivingEmploymentNo"] {
		t.Fatal("两侧未接续")
	}
	// 不得沿用原雇佣号或结束第三方。
	if old.EmploymentNo == next.EmploymentNo || old.PersonID != next.PersonID || other.PersonID != old.PersonID || other.ValidUntil != nil || other.ExitRef != nil {
		t.Fatal("并行雇佣受影响")
	}
	id := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co1"), hcmperidentifier.Kind("STAFF")).OnlyX(ctx)
	if id.ValidUntil == nil || !id.ValidUntil.Equal(a.day) {
		t.Fatal("原工号未截止")
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 2 {
		t.Fatal("并行实占被误改")
	}
}

// TestPERTransferRollback 审计末端注入故障，接收与转出两侧一起回滚。
func TestPERTransferRollback(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co2", a.day)
	failed := failOnboardAudit(a.approvalEnv)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if !failed.Load() || got["execution"] != "CHECKING" {
		t.Fatal("未触发两侧回滚")
	}
	// 分别核对重启前后的原店状态。
	a.original(t)
	restartPersonnel(t, a.reader)
	check := approvalConfirm(t, a.reader, entryAction(got, "CHECK"))
	if check["execution"] != "BLOCKED" || check["issue"] != "FLOW_NOT_APPLIED" {
		t.Fatal("回查不符")
	}
	a.original(t)
}

// original 预约保留，原关系和实占没有提前失效。
func (a *transferEnv) original(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).OnlyX(ctx)
	if job.ValidUntil != nil || job.ExitRef != nil || seat.UnitKey != "unit1" || seat.ValidUntil != nil || db.HcmPerSegment.Query().OnlyX(ctx).OrgID != 4001 {
		t.Fatal("原店变动")
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.State("HELD")).OnlyX(ctx).UnitKey != "unit2" {
		t.Fatal("预约被提前释放")
	}
}

// TestPERTransferFuture 未到生效日只可查原店，拒绝相同目标的再次送审。
func TestPERTransferFuture(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	at := time.Now().UTC().AddDate(0, 0, 2)
	q := a.source(t, "co1", at)
	saved := a.reader.call(t, transferPath+"create", q, 200)
	q["requestId"] = rand.Text()
	// 两个不同草稿不能各自消耗相同的预约。
	second := a.reader.call(t, transferPath+"create", q, 200)
	row := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	row = a.receive15(t, row)
	out := approvalConfirm(t, a.checker, approvalAction(row, "APPROVE"))
	a.reader.call(t, approvalPath+"preview", entryAction(out, "DISPATCH"), 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(second, "SUBMIT"), 409)
	a.original(t)
}

// TestPERTransferHandover 只获甲店时可暂存，不回显乙店。双侧经办按原单接手。
func TestPERTransferHandover(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.account, "transfer", "a")
	q := a.source(t, "co1", a.day)
	draft := a.checker.call(t, transferPath+"create", q, 200)
	// 交接回执不得展示接收方资料。
	if draft["handoverOnly"] != true || draft["transferTo"] != nil || draft["segmentNo"] == "segment-02" {
		t.Fatal("无权接收信息泄露")
	}
	a.checker.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 403)
	q["requestId"], q["draftCaseId"] = rand.Text(), draft["caseId"]
	a.checker.call(t, transferPath+"create", q, 403)
	a.takeDraft(t, q, draft)
}

// takeDraft 经办人看到双方，接续原修订且不能重复承接。
func (a *transferEnv) takeDraft(t *testing.T, q, draft object) {
	t.Helper()
	row := a.reader.call(t, transferPath+"create", q, 200)
	if row["caseId"] != draft["caseId"] || row["revisionNo"] != "2" || row["transferTo"] == nil {
		t.Fatal("未保留原单修订")
	}
	if a.reader.call(t, transferPath+"create", q, 200)["revisionNo"] != "2" {
		t.Fatal("重复接手")
	}
	approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
}
