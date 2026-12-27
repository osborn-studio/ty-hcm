// 正式单从实际终审续办，核准安排之外不再提供旧名单或另写到岗批准件。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// arrive0037 经办人另有本店到岗资格时可独立查验。原单、门店和本人分别从审批及登记读取。
func (x *formal0037) arrive0037(t *testing.T, v *intake0035, ap object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	perDirect(t, v.fixture, float64(x.maker.User.UserID), "execute")
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: d, before: r}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	// 仅有批准或报到不产生查验结论、工号和工作。
	w := a.arrivalWrite42(t)
	report := a.append42(t, w)
	v.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	require.Zero(t, db.HcmPerStaffOwner.Query().CountX(ctx))
	require.Zero(t, db.HcmPerArrivalCheck.Query().CountX(ctx))
	w.Expected++
	w.Source++
	w.Inspection = &data.ArrivalVisit{ID: report.ID, Episode: report.EpisodeKey, Edition: report.FactNo, At: w.At}
	check := a.append42(t, w)
	a.applyOnce16(t)
	a.checkConfirmation42(t, report, check)
	x.employed0040(t, d.ID)
}

// employed0040 取发单时没有人员号的当事人，核实一次性建档、生效和发号。
func (x *formal0037) employed0040(t *testing.T, id int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.GetX(ctx, id)
	require.Equal(t, "APPLIED", d.Stage)
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonKey(d.SubjectKey)).OnlyX(ctx)
	require.NotNil(t, d.PersonID)
	require.Equal(t, p.ID, *d.PersonID)
	require.Equal(t, "P000037", p.PersonNo)
	require.Equal(t, "ST00001", db.HcmPerStaffOwner.Query().OnlyX(ctx).StaffNo)
	require.Equal(t, "USED", db.HcmPerNumberHold.Query().OnlyX(ctx).State)
	// 上级也有工作，只检查本次雇佣及原修订。
	j := db.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(p.ID)).OnlyX(ctx)
	require.Equal(t, x.day, j.ValidFrom.Format(time.DateOnly))
	seg := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(j.ID)).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	require.Equal(t, "USED", seat.State)
	require.NotNil(t, seat.SegmentID)
	require.Equal(t, seg.ID, *seat.SegmentID)
	x.pay0040(t, j.ID, p.ID)
}

// pay0040 工资按核准组合和独立金额引用生效，证卡资料按人保留。
func (x *formal0037) pay0040(t *testing.T, job, person int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	pay := db.HcmPerPay.Query().OnlyX(ctx)
	require.Equal(t, job, pay.EmploymentID)
	require.Equal(t, "pay2", pay.PayGroup)
	require.Equal(t, "CNY", pay.Currency)
	require.Equal(t, "MONTH", pay.UnitKey)
	require.Equal(t, "SALARY", db.HcmPerSecret.GetX(ctx, pay.AmountID).Item)
	axis := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job), hcmperterm.Axis("PAY_BASIS")).OnlyX(ctx)
	require.Equal(t, fmt.Sprint(pay.ID), axis.ValueKey)
	// 同一人每项资料只有一个现值，卡号和开户行只用一版。
	for _, item := range []string{"NAME", "PHONE", "ID", "CARD"} {
		row := db.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.FieldCode(item), hcmperprofile.ActiveUntilIsNil()).OnlyX(ctx)
		require.NotNil(t, row.SecretID)
		require.Equal(t, item, db.HcmPerSecret.GetX(ctx, *row.SecretID).Item)
	}
}
