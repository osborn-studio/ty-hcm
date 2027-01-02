// 同公司复聘与原离职恢复按同一人员、同一雇主互斥。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"testing"
	"time"
)

// TestPER0051FormalRehire 离职已确认后允许申请恢复，同公司复聘办理中及生效后均不再允许。
func TestPER0051FormalRehire(t *testing.T) {
	catalog := func(rows []object) []object { return detailCatalog5(formalExitCatalog52(rows)) }
	a, done := confirmedRehireWith51(t, catalog)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 200)
	// 复聘当天重新发单，沿用本人的账号与核验后的人员根。
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	d := a.register0037(t)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
	current := (formalApplicant0037{Phone: "+8613900000399", Card: "000009876543"}).applicant0037(1)
	v, ap := a.approveRehire51(t, d, current)
	a.rejoin51(t, v, ap)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
	a.rehireNumber51(t, d.RevisionID)
	a.rehireDetail51(t, current, d.RevisionID)
}

// rehireDetail51 复聘重新采集的手机、工资卡及原件不能从旧版回读。
func (a *formalExit52) rehireDetail51(t *testing.T, current formalApplicant0037, revision int64) {
	t.Helper()
	// 原工号沿用时，详情也须按复聘后生效的新工作读取。
	a.grant52(t, a.maker.User.UserID, "handle")
	q, item := detailRow5(t, a.formal0037, "ST00001")
	fields := item["fields"].(object)
	require.Equal(t, "ST00001", fields["staffNo"])
	require.Equal(t, a.today0037(), fields["date"])
	require.True(t, a.openMasked16(t, q, item, "identity.number") == current.Identity)
	require.True(t, fields["phone"] == current.Phone)
	require.True(t, a.openMasked16(t, q, item, "bank.number") == current.Card)
	a.oldRehireDetail51(t, q, revision)
}

// oldRehireDetail51 旧版已生效复聘没有资料用途，不得自动沿用已离职工作。
func (a *formalExit52) oldRehireDetail51(t *testing.T, q object, revision int64) {
	t.Helper()
	db := a.db.Client
	id := db.HcmPerEmployment.Query().Where(j.RevisionID(revision)).OnlyIDX(a.ctx)
	// 单项漏登只隐藏对应资料，其他内容仍须逐项核权。
	uses := db.HcmPerRetention.Delete().Where(r.EmploymentID(id), r.ScopeKey(fmt.Sprintf("profile:%d:ID", id)))
	require.Equal(t, 1, uses.ExecX(a.ctx))
	a.checkPartialDetails(t, q)
	card := db.HcmPerRetention.Delete().Where(r.EmploymentID(id), r.ScopeKey(fmt.Sprintf("profile:%d:CARD", id)))
	require.Equal(t, 1, card.ExecX(a.ctx))
	withoutCard := a.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	require.NotEmpty(t, withoutCard["fields"].(object)["phone"])
	require.NotContains(t, withoutCard["fields"], "bank.number")
	require.NotContains(t, withoutCard["fields"], "bank.missing")
	require.NotContains(t, maskOf16(withoutCard), "bank.number")
	require.Equal(t, 2, db.HcmPerRetention.Delete().Where(r.EmploymentID(id), r.ProfileIDNotNil()).ExecX(a.ctx))
	// 整份旧工作未登记时只能看已获权的工作资料。
	item := a.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	require.Equal(t, "ST00001", item["fields"].(object)["staffNo"])
	for _, field := range []string{"identity.number", "identity.missing", "phone", "bank.number", "bank.missing"} {
		require.NotContains(t, item["fields"], field)
		require.NotContains(t, maskOf16(item), field)
	}
}

// checkPartialDetails 证件用途缺失时不展示号码、类型或照片，也不误报缺件。
func (a *formalExit52) checkPartialDetails(t *testing.T, q object) {
	t.Helper()
	item := a.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	fields := item["fields"].(object)
	for _, field := range []string{"identity.number", "identity.kind", "identity.missing"} {
		require.NotContains(t, fields, field)
		require.NotContains(t, maskOf16(item), field)
	}
	require.NotContains(t, item["photos"], "ID_BOTH")
	require.NotEmpty(t, fields["phone"])
	require.NotEmpty(t, a.openMasked16(t, q, item, "bank.number"))
	// 证件用途缺失时，直接请求「查看」同样被拒。
	a.reader.call(t, maskReveal16, maskQuery16(q, "identity.number"), 403)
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
	return confirmedRehireWith51(t, formalExitCatalog52)
}

// confirmedRehireWith51 可在同一套正式流程中附加名册查阅职责。
func confirmedRehireWith51(t *testing.T, catalog func([]object) []object) (*formalExit52, object) {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	yesterday := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog, Entry: yesterday})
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

// approveRehire51 已无在职工作，由本人重新填报资料、重拍并交独立核验。
func (a *formalExit52) approveRehire51(t *testing.T, d *ent.HcmPerDocket, current formalApplicant0037) (*intake0035, object) {
	t.Helper()
	v, f := a.selfOpen0035(t, d)
	view := v.selfRead0037(t, f)
	require.Contains(t, view["allowed"], "phone")
	v.selfSave0037(t, f, current.details0037())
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
