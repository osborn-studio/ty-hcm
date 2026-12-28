// P70 在真实入职和离职草稿上，对同公司与跨公司分别并发送审。
package server_test

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0033ExitRace 两份各有独立来源的同公司离职草稿均可预览，同时确认只受理一份。
func TestPER0033ExitRace(t *testing.T) {
	a := exitSetup(t)
	originalUse0033(t, a)
	a.publishExit0033(t, "row-a")
	q1, q2 := a.draftExit0033(t, "co1"), a.draftExit0033(t, "co1")
	installPool0015(t, a.fixture)
	legacyExitInventory(t, a.fixture)
	got := a.runExit0033(t, q1, q2)
	win, lose := perContentionWinner(t, got)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	// 不按返回次序推断，数据库应只有一个在办和一个未受理的原草稿。
	held := db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).OnlyX(ctx)
	left := db.HcmRevision.Query().Where(r.CaseID(perContentionCaseID(t, lose.action))).OnlyX(ctx)
	if held.CaseID != perContentionCaseID(t, win.action) || held.Kind != "EXIT" || left.ApprovalState != "DRAFT" || left.AcceptNo != nil {
		t.Fatal("冲突未保留原稿或错占在办")
	}
	approvalConfirm(t, a.checker, approvalAction(win.reply, "APPROVE"))
	a.working0033(t, 1)
}

// TestPER0033ExitCompanies 同一人两份有效工作可在各自的公司独立提交并批准，不提前结束原工作。
func TestPER0033ExitCompanies(t *testing.T) {
	a := exitSetup(t)
	a.exitOther(t)
	a.publishExit0033(t, "row-a")
	a.publishExit0033(t, "row-b")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	job := db.HcmPerEmployment.Query().Where(j.EmployerKey("co2")).OnlyX(ctx)
	a.policy(t, "APPROVAL", "term-period-"+job.EmploymentNo, object{"bookId": fmt.Sprint(a.book.ID), "employmentNo": job.EmploymentNo, "company": "co2", "lockedThrough": "", "scheduledFrom": "", "reviewed": true})
	// 第二份工作从今天起，两个离职单的最后工作日都选今天。
	a.day = a.day.AddDate(0, 0, 1)
	one, two := a.draftExit0033(t, "co1"), a.draftExit0033(t, "co2")
	installPool0015(t, a.fixture)
	for _, result := range a.runExit0033(t, one, two) {
		if result.code != 200 {
			t.Fatal("不同公司互相阻断", result.code, result.reply["reason"])
		}
		approvalConfirm(t, a.checker, approvalAction(result.reply, "APPROVE"))
	}
	a.working0033(t, 2)
}

// publishExit0033 按实际来源公司发布同一个门店的独立离职规则。
func (a *termEnv) publishExit0033(t *testing.T, source string) {
	t.Helper()
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	rule["source"].(object)["sourceKey"] = source
	a.call(t, exitPath+"publish", rule, 200)
}

// draftExit0033 从原雇佣取公司、人员和雇佣号，使用真实离职入口生成草稿。
func (a *termEnv) draftExit0033(t *testing.T, company string) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	job := db.HcmPerEmployment.Query().Where(j.EmployerKey(company)).OnlyX(ctx)
	x := *a
	x.job = job.EmploymentNo
	draft := a.reader.call(t, exitPath+"create", x.exitSourceFor(t, exitList(), company), 200)
	rev := db.HcmRevision.Query().Where(r.CaseID(perContentionCaseID(t, draft))).OnlyX(ctx)
	f := issueInput(t, a.approvalEnv, rev)
	f.subject = db.HcmPerPerson.GetX(ctx, job.PersonID).PersonKey
	// 第 8 批发单登记尚未合入，只准备原登记，互斥和在办完全由送审事务落地。
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return f.exitDocket0033(t, tx, job)
	})
	ensure(t, attempt.Err)
	return draft
}

// exitDocket0033 用锁内同一原单的人员、公司和工作键关联原草稿。
func (f issueInput14) exitDocket0033(t *testing.T, tx *ent.Tx, job *ent.HcmPerEmployment) error {
	t.Helper()
	ctx, row := viewer.NewSystemViewerContext(t.Context()), f.revision
	return tx.HcmPerDocket.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCaseID(row.CaseID).SetRootCaseID(row.CaseID).
		SetRevisionID(row.ID).SetKind("EXIT").SetSubjectKey(f.subject).SetCompanyKey(job.EmployerKey).SetPersonID(job.PersonID).
		SetEmploymentID(job.ID).SetOrgID(4001).SetOwnerMember(row.OwnerMemberID).SetOwnerBindingID(row.OwnerBindingID).SetStage("SUBMIT").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest("exit-basis").SetForm([]byte("{}")).Exec(ctx)
}

// runExit0033 两个独立预览均在企业没有已受理离职时取得。
func (a *termEnv) runExit0033(t *testing.T, one, two object) [2]perContentionResult {
	t.Helper()
	first := pendingAction(t, a.reader, approvalAction(one, "SUBMIT"))
	second := pendingAction(t, a.reader, approvalAction(two, "SUBMIT"))
	if a.db.Client.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("草稿已占在办")
	}
	return perContentionRun(t, a.reader, first, second)
}

// working0033 每家公司只有一份已批准离职，送审批准确实未改写在职工作。
func (a *termEnv) working0033(t *testing.T, count int) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	approved := db.HcmRevision.Query().Where(r.FormKey("exit"), r.ApprovalState("APPROVED")).CountX(ctx)
	jobs := db.HcmPerEmployment.Query().Where(j.ValidUntilIsNil()).AllX(ctx)
	holds := db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil(), e.Kind("EXIT")).AllX(ctx)
	if approved != count || len(jobs) != count || len(holds) != count {
		t.Fatal("错误的工作或离职单数", approved, len(jobs), len(holds))
	}
	// 按公司核对在办和原雇佣一一对应，不按查询顺序配对。
	byCompany := map[string]bool{}
	for _, h := range holds {
		if h.CompanyKey == nil || byCompany[*h.CompanyKey] {
			t.Fatal("同公司重复在办或缺所在公司")
		}
		byCompany[*h.CompanyKey] = true
	}
	for _, job := range jobs {
		if job.PersonID != jobs[0].PersonID || !byCompany[job.EmployerKey] || job.ExitRef != nil {
			t.Fatal("工作归属或状态变化")
		}
	}
}
