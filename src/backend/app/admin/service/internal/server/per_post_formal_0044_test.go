// 0044 主岗变更在同一工作内换岗位。岗位和编制另行正式核准，不手插目标凭证。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// TestPER0044FormalPostChange 同店换岗只按新岗位和其独立额度生效，原岗截至前日。
func TestPER0044FormalPostChange(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.grant7(t, a.reader, "transfer", "a")
	a.grant7(t, a.checker, "transfer_approve", "a")
	a.rule7(t, "transfer", "")
	a.advance7(t, 1)
	before := a.segment7("PRIMARY")
	oldSeat := a.seat44(t, before.ID)
	sent := a.send7(t, movePath44, a.postInput44())
	a.apply7(t, sent)
	a.postResult44(t, before, oldSeat)
}

// postInput44 只提交本人工作、期望版本和目录中的新岗位，不算薪也不指定接收人。
func (a *formalMove7) postInput44() object {
	q := a.action7(1)
	q["kind"] = "TRANSFER"
	q["target"] = object{"company": "co1", "objectId": "a", "position": "post2", "departmentId": "4001",
		"relation": "FULL_TIME", "payGroup": "pay2", "occupy": true, "transferType": "INTERNAL"}
	return q
}

// seat44 指定任职段当前的唯一实占，排除上级和旧样本。
func (a *formalMove7) seat44(t *testing.T, segment int64) *ent.HcmPerSeat {
	t.Helper()
	return a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(segment), hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).OnlyX(a.ctx)
}

// postResult44 原岗截止于生效日前一日，新岗同日按新岗位和额度实占。
func (a *formalMove7) postResult44(t *testing.T, before *ent.HcmPerSegment, old *ent.HcmPerSeat) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	rows := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(a.job.ID), hcmpersegment.Kind("PRIMARY")).Order(hcmpersegment.ByValidFrom()).AllX(ctx)
	if len(rows) != 2 || rows[0].ID != before.ID {
		t.Fatal("换岗未形成前后两段主岗", len(rows))
	}
	prev, next := rows[0], rows[1]
	day := prev.ValidUntil
	if day == nil || day.Format(time.DateOnly) != a.date7(1) || !next.ValidFrom.Equal(*day) || next.ValidUntil != nil ||
		next.PositionKey != "post2" || next.OrgID != before.OrgID || next.PayGroup != before.PayGroup || prev.RevisionID == next.RevisionID {
		t.Fatal("前后岗位日期、部门或工资组不符")
	}
	a.postSeat44(t, old, next)
}

// postSeat44 原占当日释放，新岗按新额度独立实占且沿用同一份额。
func (a *formalMove7) postSeat44(t *testing.T, old *ent.HcmPerSeat, next *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	seat := a.seat44(t, next.ID)
	cur := db.HcmPerSeat.GetX(ctx, old.ID)
	if cur.State != "RELEASED" || cur.ValidUntil == nil || seat.ID == old.ID || seat.State != "USED" ||
		seat.QuotaKey != "quota2" || seat.ShareKey != old.ShareKey || !seat.ValidFrom.Equal(*cur.ValidUntil) || seat.ValidUntil != nil ||
		seat.SegmentID == nil || *seat.SegmentID != next.ID {
		t.Fatal("原占未按日释放或新岗未独立实占")
	}
	a.postKeep44(t, next)
}

// postKeep44 换岗不动用工状态、关系、工号、工资，也不另建工作。
func (a *formalMove7) postKeep44(t *testing.T, next *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.ID(a.job.ID)).OnlyX(ctx)
	// 换岗不改工作抬头，工号、状态、关系和工资均沿用原行。
	number := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.PersonID(job.PersonID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	status := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job.ID), hcmperterm.Axis("STATUS")).OnlyX(ctx)
	relation := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job.ID), hcmperterm.Axis("RELATION")).OnlyX(ctx)
	if job.EmploymentNo != a.job.EmploymentNo || job.PersonID != a.job.PersonID || !job.ValidFrom.Equal(a.entry) ||
		number.ValidUntil != nil || !number.ValidFrom.Equal(a.entry) || status.ValueKey != "REGULAR" || relation.ValueKey != job.RelationKind ||
		db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(job.ID)).CountX(ctx) != 1 || next.Version == 0 {
		t.Fatal("换岗改写了工作、工号、状态、关系或工资")
	}
}
