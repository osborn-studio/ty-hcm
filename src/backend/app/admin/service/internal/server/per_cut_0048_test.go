// 已到岗的岗位跨越额度版本，调入时须逐片处理，不得延长或留下未来实占。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// slicedArrival48 跨两个连续的正式额度版本提交到岗，确认后再发起调入。
func slicedArrival48(t *testing.T, middle bool) (*transferEnv, *fixture) {
	t.Helper()
	x := approvalAt(t, transferItems, "4001")
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(ctx)
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 16, 0, 0, 0, 0, time.UTC)
	a := &transferEnv{termEnv: &termEnv{x, day, "", id}}
	a.history(t)
	a.arriveInSlices48(t, middle)
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	// 接收方资质和执行权限单独授予。
	a.receivingOrg(t)
	a.rights(t, true)
	a.allowPeriod(t, "", "")
	officer := a.recoveryAgent(t)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	a.seedTransferPay48(t, moveVault47(t, a.reader, a.checker, officer).Reader(1, "SALARY", 1))
	seedMatrix12(t, a.approvalEnv, "co2")
	return a, officer
}

// arriveInSlices48 额度版本在入职前批准，送审与到岗走真实预留和转实。
func (a *transferEnv) arriveInSlices48(t *testing.T, middle bool) {
	t.Helper()
	guardSlices51(t, a.fixture)
	spec := onboardFixture(t, a.approvalEnv)
	start := a.day.AddDate(0, 0, -1)
	if middle {
		start = a.day.AddDate(0, 0, -3)
	}
	catalog0032(t, a.db.Client, 4001, start)
	if middle {
		a.moreCapacity48(t)
	}
	// 不在到岗后补造实占，日期和切片都取自实际批准原件。
	saved := a.completeEntryOn(t, true, start.Format(time.DateOnly))
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	if middle {
		a.fourSeats48(t, spec, sent)
		return
	}
	arrivalSlices0032(t, a.approvalEnv, spec, sent)
}

// TestPER0048CutBoundary 第二片起日即调入日，前片保留实际期间，后片没有实际占用日。
func TestPER0048CutBoundary(t *testing.T) {
	a, officer := slicedArrival48(t, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().Order(ent.Asc(u.FieldValidFrom)).AllX(ctx)
	if len(old) != 2 || !old[1].ValidFrom.Equal(a.day) || old[0].ValidUntil == nil || !old[0].ValidUntil.Equal(a.day) {
		t.Fatal("缺少相邻两片已转实的原额")
	}
	ready := a.approveArrival48(t, a.paidInput48(t, a.destination("co2"), "co2"))
	a.confirmMove44(t, officer, ready)
	// 重放后的原片不能再次退额，零天片必须仍然可追溯。
	before := db.HcmPerSeat.GetX(ctx, old[0].ID)
	after := db.HcmPerSeat.GetX(ctx, old[1].ID)
	if !sameEnd48(before.ValidUntil, old[0].ValidUntil) || !before.ValidFrom.Equal(old[0].ValidFrom) || after.ValidUntil == nil ||
		!after.ValidFrom.Equal(a.day) || !after.ValidUntil.Equal(after.ValidFrom) || after.State != "RELEASED" || after.ReleaseRef == nil || after.Version != old[1].Version+1 {
		t.Fatal("调动日错误改写旧片或退还未来整片")
	}
	if db.HcmPerSeat.Query().Where(u.State("USED"), u.ValidUntilIsNil()).OnlyX(ctx).SegmentNo != ready["segmentNo"] {
		t.Fatal("目标岗位未唯一转实")
	}
}

// moreCapacity48 原政策另两道额度边界都在调入日以后。
func (a *transferEnv) moreCapacity48(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	future := a.day.AddDate(0, 0, 2)
	last := future.AddDate(0, 0, 2)
	row := db.HcmPerCapacity.Query().Where(c.ValidUntilIsNil()).OnlyX(ctx)
	db.HcmPerCapacity.UpdateOne(row).SetValidUntil(future).AddVersion(1).ExecX(ctx)
	db.HcmPerCapacity.CreateBulk(limit0032(db, row.PolicyID, 4001, future).SetValidUntil(last), limit0032(db, row.PolicyID, 4001, last)).ExecX(ctx)
}

// fourSeats48 以同一修订号申请并把四片全部转实。
func (a *transferEnv) fourSeats48(t *testing.T, spec, sent object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	rev := db.HcmRevision.Query().OnlyX(ctx)
	no := db.HcmPerSeat.Query().FirstX(ctx).SegmentNo
	spec["arrivalDate"], spec["segmentNo"], spec["revisionId"] = rev.BusinessDate.Format(time.DateOnly), no, fmt.Sprint(rev.ID)
	a.policy(t, "APPROVAL", "entry-"+no, spec)
	if approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))["execution"] != "APPLIED" || db.HcmPerSeat.Query().Where(u.State("USED"), u.SegmentNo(no)).CountX(ctx) != 4 {
		t.Fatal("四片到岗没有全部转实")
	}
}

// TestPER0048CutMiddle 一片已截止，一片跨调动日，后两片均未启用。
func TestPER0048CutMiddle(t *testing.T) {
	a, officer := slicedArrival48(t, true)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().Order(ent.Asc(u.FieldValidFrom)).AllX(ctx)
	ready := a.approveArrival48(t, a.paidInput48(t, a.destination("co2"), "co2"))
	a.confirmMove44(t, officer, ready)
	rows := db.HcmPerSeat.Query().Where(u.SegmentNo(old[0].SegmentNo)).Order(ent.Asc(u.FieldValidFrom)).AllX(ctx)
	if len(rows) != 4 || rows[0].Version != old[0].Version || !sameEnd48(rows[0].ValidUntil, old[0].ValidUntil) {
		t.Fatal("已截止片被改动")
	}
	// 只截断仍覆盖调动日的片，后续各片的终点分别等于自己的起点。
	expected := []time.Time{a.day, old[2].ValidFrom, old[3].ValidFrom}
	for i, end := range expected {
		r := rows[i+1]
		if r.ID != old[i+1].ID || !r.ValidFrom.Equal(old[i+1].ValidFrom) || r.ValidUntil == nil || !r.ValidUntil.Equal(end) || r.State != "RELEASED" || r.Version != old[i+1].Version+1 || r.ReleaseRef == nil {
			t.Fatal("席位释放范围或版本错误", i+1)
		}
	}
}
