// 正式单从实际终审续办，核准安排之外不再提供旧名单或另写到岗批准件。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// arrive0037 经办人另有本店到岗资格时可独立查验。原单、门店和本人分别从审批及登记读取。
func (x *formal0037) arrive0037(t *testing.T, v *intake0035, ap object) *ent.HcmPerEmployment {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	if x.people == 0 {
		perDirect(t, v.fixture, float64(x.maker.User.UserID), "execute")
	}
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: d, before: db.HcmRevision.GetX(ctx, d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	report, check := a.formalVisit0037(t, v)
	// 已经亲验原件的代录稿仍需独立完成本人确认。
	if d.FillMode == "PROXY" {
		x.confirmProxy0036(t, v, a)
	}
	a.applyAdded16(t, x.added0037())
	a.checkConfirmation42(t, report, check)
	return x.employed0040(t, d.ID)
}

// formalVisit0037 仅有批准或报到不产生查验结论、工号和工作。
func (a *registeredExecution) formalVisit0037(t *testing.T, v *intake0035) (*ent.HcmPerArrival, *ent.HcmPerArrival) {
	t.Helper()
	db, ctx, d, ap := v.db.Client, v.ctx, a.docket, a.ready
	w := a.arrivalWrite42(t)
	report := a.append42(t, w)
	v.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	require.Zero(t, db.HcmPerStaffOwner.Query().Where(hcmperstaffowner.SubjectKey(d.SubjectKey), hcmperstaffowner.CompanyKey(d.CompanyKey)).CountX(ctx))
	require.Zero(t, db.HcmPerArrivalCheck.Query().Where(hcmperarrivalcheck.RevisionID(d.RevisionID)).CountX(ctx))
	w.Expected++
	w.Source++
	w.Inspection = &data.ArrivalVisit{ID: report.ID, Episode: report.EpisodeKey, Edition: report.FactNo, At: w.At}
	return report, a.append42(t, w)
}

// employed0040 取发单时没有人员号的当事人，核实一次性建档、生效和发号。
func (x *formal0037) employed0040(t *testing.T, id int64) *ent.HcmPerEmployment {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.GetX(ctx, id)
	require.Equal(t, "APPLIED", d.Stage)
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonKey(d.SubjectKey)).OnlyX(ctx)
	require.NotNil(t, d.PersonID)
	require.Equal(t, p.ID, *d.PersonID)
	x.people += x.added0037()
	c := x.companies[d.CompanyKey]
	c.issued++
	require.Equal(t, x.number0037(), p.PersonNo)
	require.Equal(t, fmt.Sprintf("%s%05d", c.prefix, c.issued), db.HcmPerStaffOwner.Query().Where(hcmperstaffowner.SubjectKey(d.SubjectKey), hcmperstaffowner.CompanyKey(d.CompanyKey)).OnlyX(ctx).StaffNo)
	require.Equal(t, "USED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(d.RevisionID)).OnlyX(ctx).State)
	// 上级也有工作，只检查本次雇佣及原修订。
	j := db.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(p.ID), hcmperemployment.RevisionID(d.RevisionID)).OnlyX(ctx)
	require.Equal(t, x.day, j.ValidFrom.Format(time.DateOnly))
	seg := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(j.ID)).OnlyX(ctx)
	x.placement0040(t, j, seg)
	x.checkSeat0040(t, d, seg)
	x.pay0040(t, j.ID, p.ID)
	return j
}

// placement0040 初始主职须写正式岗位核准的部门和上级。有试用时保留计划止日，否则不得生成。
func (x *formal0037) placement0040(t *testing.T, j *ent.HcmPerEmployment, seg *ent.HcmPerSegment) {
	t.Helper()
	require.NotNil(t, seg.DepartmentID)
	require.Equal(t, int64(4001), *seg.DepartmentID)
	require.NotNil(t, seg.SupervisorID)
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, x.supervisor, db.HcmPerPerson.GetX(ctx, *seg.SupervisorID).PersonKey)
	status := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(j.ID), hcmperterm.Axis("STATUS")).OnlyX(ctx)
	// 试用只登记计划提醒，正式入职不产生计划结束日。
	if x.person.TrialDays > 0 {
		require.Equal(t, "PROBATION", status.ValueKey)
		require.NotNil(t, status.PlannedUntil)
		// 计划止日为试用结束次日，只作提醒。
		require.Equal(t, j.ValidFrom.AddDate(0, 0, x.person.TrialDays+1).Format(time.DateOnly), status.PlannedUntil.Format(time.DateOnly))
		return
	}
	require.Equal(t, "REGULAR", status.ValueKey)
	require.Nil(t, status.PlannedUntil)
}

// pay0040 工资按核准组合和独立金额引用生效，证卡资料按人保留。
func (x *formal0037) pay0040(t *testing.T, job, person int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	pay := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(job)).OnlyX(ctx)
	require.Equal(t, job, pay.EmploymentID)
	require.Equal(t, "pay2", pay.PayGroup)
	require.Equal(t, "CNY", pay.Currency)
	require.Equal(t, "MONTH", pay.UnitKey)
	require.Equal(t, "SALARY", db.HcmPerSecret.GetX(ctx, pay.AmountID).Item)
	relation := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job), hcmperterm.Axis("RELATION")).OnlyX(ctx)
	require.Equal(t, x.person.Relation, relation.ValueKey)
	require.True(t, relation.ValidFrom.Equal(pay.ValidFrom))
	axis := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job), hcmperterm.Axis("PAY_BASIS")).OnlyX(ctx)
	require.Equal(t, fmt.Sprint(pay.ID), axis.ValueKey)
	x.profile0040(t, person)
}

// profile0040 建档时个人资料应按本人及实际雇佣生效。
func (x *formal0037) profile0040(t *testing.T, person int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	// 同一人每项资料只有一个现值，卡号和开户行只用一版。
	for _, item := range []string{"NAME", "PHONE", "ID", "CARD"} {
		row := db.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.FieldCode(item), hcmperprofile.ActiveUntilIsNil()).OnlyX(ctx)
		require.NotNil(t, row.SecretID)
		require.Equal(t, item, db.HcmPerSecret.GetX(ctx, *row.SecretID).Item)
	}
}

// checkSeat0040 免占主岗不得形成实占，核准原因必须按用途独立密封。
func (x *formal0037) checkSeat0040(t *testing.T, d *ent.HcmPerDocket, seg *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	seats := db.HcmPerSeat.Query().Where(hcmperseat.RevisionID(d.RevisionID))
	require.Equal(t, x.person.Exempt, seg.SeatExempt)
	if x.person.Exempt {
		require.Zero(t, seats.CountX(ctx))
		require.NotNil(t, seg.ExemptRef)
		require.Equal(t, "EXEMPT_REASON", db.HcmPerSecret.GetX(ctx, *seg.ExemptRef).Item)
		return
	}
	// 占编主岗只核实本次申请，不能把上级的实占算入。
	seat := seats.OnlyX(ctx)
	require.Equal(t, "USED", seat.State)
	require.NotNil(t, seat.SegmentID)
	require.Equal(t, seg.ID, *seat.SegmentID)
}
