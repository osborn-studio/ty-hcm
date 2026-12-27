// 0044 通过独立人事命令在真实锁内建单，不预置审批来源或办理登记。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

const movePath44 = "enterprise-personnel/moves/create"

// moveSetup44 昨日到岗使用既有合成数据，办理人和审批人分别登录。
func moveSetup44(t *testing.T) *termEnv {
	t.Helper()
	a := setupTermCatalog(t, closingItems0017)
	perDirect(t, a.fixture, a.userID, "term_execute")
	a.publishTerms(t)
	reasonVault0016(t, a.reader)
	installPool0015(t, a.fixture)
	return a
}

// moveInput44 只提交实际雇佣、预期版本和业务意图。
func (a *termEnv) moveInput44(t *testing.T, offset int) object {
	t.Helper()
	j := a.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job, "expectedVersion": fmt.Sprint(j.Version),
		"effectiveOn": a.day.AddDate(0, 0, offset).Format(time.DateOnly), "kind": "PROBATION", "reason": "合成转正说明"}
}

// TestPER0044Docket 原单、经办关系、实际审批与指令必须关联，重放不能重复切段。
func TestPER0044Docket(t *testing.T) {
	a := moveSetup44(t)
	officer := a.approvalAgent(t, "term_execute")
	reasonVault0016(t, officer)
	q := a.moveInput44(t, 0)
	draft := a.reader.call(t, movePath44, q, 200)
	if a.reader.call(t, movePath44, q, 200)["caseId"] != draft["caseId"] {
		t.Fatal("重复建单")
	}
	a.checkMove44(t)
	// 经办人即使具备一般授权也不能审批本人送审的单据。
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.statusAt(t, 0, "PROBATION")
	a.confirmMove44(t, officer, ready)
	a.statusAt(t, -1, "PROBATION")
	a.statusAt(t, 0, "REGULAR")
	a.checkCounts(t, 2, 0)
}

// confirmMove44 通过后仍由独立实办人单独确认。
func (a *termEnv) confirmMove44(t *testing.T, officer *fixture, ready object) {
	t.Helper()
	dispatch := entryAction(ready, "DISPATCH")
	a.reader.call(t, approvalPath+"preview", dispatch, 403)
	if approvalConfirm(t, officer, dispatch)["execution"] != "APPLIED" || officer.call(t, approvalPath+"change", dispatch, 200)["execution"] != "APPLIED" {
		t.Fatal("转正未生效或重放丢失")
	}
}

// checkMove44 必须在送审之前具备真实员工、工作和经办记录。
func (a *termEnv) checkMove44(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	h := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RoleCode("HANDLER")).OnlyX(ctx)
	if d.PersonID == nil || d.EmploymentID == nil || d.Stage != "SUBMIT" || h.RevisionID != d.RevisionID || h.RoleBindingID != d.OwnerBindingID {
		t.Fatal("送审前原单不完整")
	}
}

// sentMove44 从真实工作创建变更并送审。
func (a *termEnv) sentMove44(t *testing.T, q object) object {
	t.Helper()
	draft := a.reader.call(t, movePath44, q, 200)
	return approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
}

// TestPER0044Future 预约后不能提前执行，原有草稿也不得再次抢占。
func TestPER0044Future(t *testing.T) {
	a := moveSetup44(t)
	officer := a.approvalAgent(t, "term_execute")
	old := a.reader.call(t, movePath44, a.moveInput44(t, 0), 200)
	sent := a.sentMove44(t, a.moveInput44(t, 1))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(old, "SUBMIT"), 409)
	a.statusAt(t, 1, "PROBATION")
	a.checkCounts(t, 1, 0)
}

// TestPER0044Lock 批准前新增锁期，旧预览不可用，工作和指令均无改动。
func TestPER0044Lock(t *testing.T) {
	a := moveSetup44(t)
	sent := a.sentMove44(t, a.moveInput44(t, 0))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("term")).OnlyX(ctx)
	c := &closing0017{termEnv: a, row: r}
	c.lock(t)
	a.checker.call(t, approvalPath+"change", q, 409)
	if db.HcmRevision.GetX(ctx, r.ID).ApprovalState != "PENDING" || db.HcmPerInstruction.Query().CountX(ctx) != 0 {
		t.Fatal("锁期后仍然批准或派单")
	}
	a.checkCounts(t, 1, 0)
}

// TestPER0044Mapping 执行预览后移除组织主账覆盖，不产生已切开的前段。
func TestPER0044Mapping(t *testing.T) {
	a := moveSetup44(t)
	officer := a.approvalAgent(t, "term_execute")
	sent := a.sentMove44(t, a.moveInput44(t, 0))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	q := pendingAction(t, officer, entryAction(ready, "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	link := db.HcmBookOrg.Query().Where(hcmbookorg.BookID(a.book.ID), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).OnlyX(ctx)
	db.HcmBookOrg.UpdateOne(link).SetValidUntil(coverageLocalDay(t, a.approvalEnv, a.day)).ExecX(ctx)
	officer.call(t, approvalPath+"change", q, 409)
	if db.HcmPerTerm.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("组织失效仍切断原试用状态")
	}
	a.checkCounts(t, 1, 0)
}
