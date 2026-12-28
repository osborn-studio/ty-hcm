// 0044 通过独立人事命令在真实锁内建单，不预置审批来源或办理登记。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

const movePath44 = "enterprise-personnel/moves/create"

// moveSetup44 昨日到岗使用既有合成数据，办理人和审批人分别登录。
func moveSetup44(t *testing.T) *termEnv {
	t.Helper()
	a := setupTermCatalog(t, closingItems0017)
	// 执行确认由独立实办人取得，发起人不在本组用例内持有执行权。
	a.publishTerms(t)
	moveVault47(t, a.reader)
	installPool0015(t, a.fixture)
	return a
}

// movePolicySetup44 切换后新送审须有双人核准政策规则，按新入口发布当日异动规则。
func movePolicySetup44(t *testing.T) *termEnv {
	t.Helper()
	catalog := func(items []object) []object { return policyActions11(closingItems0017(items)) }
	a := setupTermCatalog(t, catalog)
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	d := a.routeConfig11(t, "term", routeSteps11(""))
	d.Draft.From = a.day.Format(time.DateOnly)
	a.confirmDraft11(t, configActor11(t, a.reader), configActor11(t, a.checker), d)
	moveVault47(t, a.reader)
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
	moveVault47(t, officer)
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

// TestPER0044GradeDocket 经办选择职级后按原单审批，不能跳过原工作和权限核验。
func TestPER0044GradeDocket(t *testing.T) {
	a := movePolicySetup44(t)
	operator := a.approvalAgent(t, "term_execute")
	a.allowPeriod(t, "", "")
	cutover18(t, a.approvalEnv)
	operator = perLoginHTTP(t, a.fixture, operator.login)
	// 复用重启后的会话和密封设施，不回接停用前的平台。
	moveAfterCut44(t, a.reader, a.checker, operator)
	q := a.moveInput44(t, 0)
	q["kind"], q["target"] = "GRADE", object{"grade": "rank-3"}
	draft := a.reader.call(t, movePath44, q, 200)
	a.checkMove44(t)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.confirmMove44(t, operator, ready)
	a.checkCounts(t, 2, 0)
	a.statusAt(t, 0, "PROBATION")
}

// TestPER0044SameStore 原工作换岗只批准一步，无接收人，预约转实仍使用真实岗位和名额。
func TestPER0044SameStore(t *testing.T) {
	t.Helper()
	a := transferSetup(t, true)
	operator := a.recoveryAgent(t)
	operator = perLoginHTTP(t, a.fixture, operator.login)
	a.allowPeriod(t, "", "")
	a.seedTransferPay48(t, moveVault47(t, a.reader, a.checker, operator).Reader(1, "SALARY", 1))
	installPool0015(t, a.fixture)
	c := storeRoute15{"TRANSFER", true}
	target := c.target(t, a)
	a.localPosition44(t, "co1")
	// 换岗不能凭请求指定是否需要接收。
	q := a.paidInput48(t, target, "co1")
	sent := a.sentMove44(t, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	d := a.db.Client.HcmPerDocket.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	a.assertSteps15(t, d.RevisionID, []string{"approve"})
	a.confirmMove44(t, operator, ready)
	a.checkLocalPost44(t)
}

// localPosition44 占用和免占都需在同店具有核准岗位。
func (a *transferEnv) localPosition44(t *testing.T, company string) {
	t.Helper()
	a.post44(t, company, 4001)
}

// post44 两店的有效部门、工作地和岗位按实际组织分别签认。
func (a *transferEnv) post44(t *testing.T, company string, orgID int64) {
	t.Helper()
	positionKey, location := "otherPost", "S1"
	if orgID == 4002 {
		positionKey, location = "post2", "S2"
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(orgID), hcmorgversion.Status("ON")).OnlyX(ctx)
	raw, digest := digestSpec(t, object{"position": positionKey, "quota": "quota2"})
	people := db.HcmPersonBinding.Query().IDsX(ctx)
	rule := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("other-post").SetRevisionNo(1).SetApprovalRef("review").
		SetValidFrom(a.day).SetSpec(raw).SetDigest(digest).SetState("REQUESTED").SetMakerBindingID(people[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(rule).SetState("CONFIRMED").SetCheckerBindingID(people[1]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
	// 岗位与独立占用都在本店。
	post := db.Position.Query().Where(position.Code(positionKey)).OnlyIDX(ctx)
	db.HcmPerPostVersion.Create().SetTenantID(1).SetCompanyKey(company).SetEmployerKey(company).SetPolicyID(rule.ID).SetOrgID(orgID).
		SetOrgVersionID(org.ID).SetDepartmentID(orgID).SetPositionID(int64(post)).SetPositionKey(positionKey).SetBookID(a.book.ID).
		SetLocationKey(location).SetQuotaKey("quota2").SetValidFrom(a.day).ExecX(ctx)
	db.HcmPerCapacity.Create().SetTenantID(1).SetCompanyKey(company).SetPolicyID(rule.ID).SetOrgID(orgID).SetPositionKey(positionKey).
		SetQuotaKey("quota2").SetValidFrom(a.day).SetLimitCount(1).ExecX(ctx)
}

// checkLocalPost44 原岗占用按批准日排他结束，新岗同日转实，保留雇佣。
func (a *transferEnv) checkLocalPost44(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	old := db.HcmPerSeat.Query().Where(hcmperseat.ValidUntilNotNil()).OnlyX(ctx)
	next := db.HcmPerSeat.Query().Where(hcmperseat.ValidUntilIsNil()).OnlyX(ctx)
	if job.EmploymentNo != a.job || !old.ValidUntil.Equal(a.day) || !next.ValidFrom.Equal(a.day) || next.State != "USED" || next.SegmentID == nil {
		t.Fatal("原工作或换岗实占不符")
	}
}
