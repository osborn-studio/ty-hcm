// 同公司复聘与原离职恢复按同一人员、同一雇主互斥。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"testing"
	"time"
)

// TestPER0051FormalRehire 离职已确认后允许申请恢复，同公司复聘办理中及生效后均不再允许。
func TestPER0051FormalRehire(t *testing.T) {
	a, done := confirmedRehire51(t)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 200)
	// 复聘当天重新发单，沿用本人的账号与核验后的人员根。
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	d := a.register0037(t)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
	v, ap := a.approveRehire51(t, d)
	a.rejoin51(t, v, ap)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
	a.rehireNumber51(t, d.RevisionID)
}

// rejoin51 本人重新报到并亲验，不套用新人尚无公司号的前置条件。
func (a *formalExit52) rejoin51(t *testing.T, v *intake0035, ap object) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: d, before: db.HcmRevision.GetX(ctx, d.RevisionID)}
	r := &registeredExecution{takeoverSample: sample, ready: ap}
	report := r.arrivalRow42(t, r.report42(t, r.before.BusinessDate.Format(time.DateOnly), "51"))
	// 沿用工号也不能跳过亲验。
	v.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	check := r.arrivalRow42(t, r.inspect42(t, fmt.Sprint(report.ID), 200))
	r.applyAdded16(t, 0)
	r.checkConfirmation42(t, report, check)
}

// rehireNumber51 新旧工作按排他日衔接，沿用同一个永久号主，不延长原工作。
func (a *formalExit52) rehireNumber51(t *testing.T, revision int64) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	old := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	next := db.HcmPerEmployment.Query().Where(j.RevisionID(revision)).OnlyX(ctx)
	require.NotEqual(t, old.EmploymentNo, next.EmploymentNo)
	require.Equal(t, old.PersonID, next.PersonID)
	require.Equal(t, old.EmployerKey, next.EmployerKey)
	require.NotNil(t, old.ExitRef)
	require.Equal(t, &next.ValidFrom, old.ValidUntil)
	require.Nil(t, next.ValidUntil)
	// 原工作号用途仍截止，新工作用途关联原永久号主。
	use := db.HcmPerStaffUse.Query().Where(u.Role("WORK"), u.EmploymentID(old.ID)).OnlyX(ctx)
	fresh := db.HcmPerStaffUse.Query().Where(u.Role("WORK"), u.EmploymentID(next.ID)).OnlyX(ctx)
	require.Equal(t, old.ValidUntil, use.ValidUntil)
	require.Equal(t, use.OwnerID, fresh.OwnerID)
	require.Nil(t, fresh.ValidUntil)
	require.Equal(t, use.OwnerID, db.HcmPerStaffOwner.Query().Where(o.SubjectKey(a.prior.person.PersonKey), o.CompanyKey(old.EmployerKey)).OnlyIDX(ctx))
}

// confirmedRehire51 按隔离账套日期补办，实际时钟和本人入口均已跨过截止。
func confirmedRehire51(t *testing.T) (*formalExit52, object) {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	yesterday := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52, Entry: yesterday})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, a.account, "confirm_exit")
	a.grant52(t, a.maker.User.UserID, "restore_exit")
	a.grant52(t, a.account, "restore_exit_approve")
	// 补办昨日离职，批准即停权。
	a.last = a.job.ValidFrom
	a.issue52(t)
	done := approvalConfirm(t, a.checker, entryAction(a.ready, "CONFIRM_EXIT"))
	return a, done
}

// approveRehire51 已无在职工作，由本人重新填报原资料、重拍并交独立核验。
func (a *formalExit52) approveRehire51(t *testing.T, d *ent.HcmPerDocket) (*intake0035, object) {
	t.Helper()
	v, f := a.selfOpen0035(t, d)
	view := v.selfRead0037(t, f)
	require.Contains(t, view["allowed"], "phone")
	v.selfSave0037(t, f, (formalApplicant0037{}).applicant0037(1).details0037())
	v.retake51(t, f)
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	v.readDraft0037(t)
	v.verifyAllEntries37(t)
	// 核实完成仍须另有原店历史名册权限才能沿用原号。
	q := pendingAction(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.reader.call(t, approvalPath+"change", q, 403)
	a.grant52(t, a.maker.User.UserID, "roster")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	return v, approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// retake51 逐次回读缺项，重拍证件后只剩银行卡照片。
func (v *intake0035) retake51(t *testing.T, f *fixture) {
	t.Helper()
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		body := v.selfBody0037(t, nil)
		body["truth"] = true
		msg := f.call(t, "my-entry/declare", body, 400)["message"]
		require.Contains(t, msg, "bank.photo")
		if kind == "ID_BOTH" {
			require.Contains(t, msg, "identity.photo")
		} else {
			require.NotContains(t, msg, "identity.photo")
		}
		v.selfPhoto0037(t, f, kind)
	}
}
