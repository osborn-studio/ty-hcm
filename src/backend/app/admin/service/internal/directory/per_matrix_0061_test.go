// 同一家公司两店的真实版本与目录逐叶相交，先裁剪再计数和筛选。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// rows61 可信工作与授权均为合成，原始行有禁止外传的薪资。
func rows61() []DailyAssignment {
	p := importPermit57()
	p.Request.Action, p.Request.State = "storeView", "ACTIVE"
	g := &p.Grants[0]
	g.Action, g.State = "storeView", []string{"ACTIVE"}
	g.Fields["staffNo"] = []string{"read"}
	w := rosterSample(1, 1, "甲", "0007")
	w.Fields["salary"] = "禁止展示"
	w.History = []string{"旧号"}
	x := DailyAssignment{Work: w, Company: "company", Org: 11, Request: p.Request, Grants: p.Grants}
	y := x
	y.Work, y.Org = rosterSample(2, 2, "乙", "0008"), 10
	y.Company = "other"
	return []DailyAssignment{x, y}
}

// TestPER0061Matrix 其他公司没有资料版时无行、无标签。独立店版撤原文后拒绝相应查询。
func TestPER0061Matrix(t *testing.T) {
	ctx, db := dirEntFixture(t)
	m := per.InitialFieldMatrix()
	m["storeView"]["store"] = "none"
	db.HcmPerFieldPolicy.CreateBulk(matrixRow13(db, 1, per.InitialFieldMatrix()), matrixRow13(db, 2, m).SetOrgID(10)).ExecX(ctx)
	rows := rows61()
	b := rosterBasis(rows[1].Work)
	// 用授权当天观察，排除日期差异对店版判断的影响。
	b.Today = rows[0].Request.Date
	got, e := b.Project(ctx, db, rows)
	if e != nil || len(got.Works) != 1 || got.Works[0].Fields["store"] != "甲" || got.Works[0].Fields["salary"] != "" {
		t.Fatal("越界或漏列", e)
	}
	history61(t, got)
	rows[0].Org = 10
	next, e := b.Project(ctx, db, rows)
	if e != nil || len(next.Works) != 1 || next.Epoch == got.Epoch {
		t.Fatal("门店版本未绑定", e)
	}
	if _, e = next.Page(per.DailyQuery{OrderBy: "store"}); e == nil {
		t.Fatal("按隐藏列排序")
	}
}

// TestPER0061Revocation 兼任、自办和不可见范围都不能借旧原文。
func TestPER0061Revocation(t *testing.T) {
	ctx, db := dirEntFixture(t)
	matrixRow13(db, 1, per.InitialFieldMatrix()).ExecX(ctx)
	rows := rows61()[:1]
	rows[0].Work.Root = rows[0].Request.Actor
	got, e := rosterBasis().Project(ctx, db, rows)
	if e == nil || len(got.Works) > 0 {
		t.Fatal("允许自办")
	}
	// 重置原工作，单独核验已撤授权不能沿用。
	rows = rows61()[:1]
	rows[0].Grants[0].Enabled = false
	if _, e = rosterBasis().Project(ctx, db, rows); e == nil {
		t.Fatal("允许撤权")
	}
	rows = rows61()
	rows[1].Request.Actor = "另一账号"
	if _, e = rosterBasis().Project(ctx, db, rows); e == nil {
		t.Fatal("混用身份")
	}
}

// TestPER0061Observation 导出或详情不能沿用其他观察日、在职行的授权。
func TestPER0061Observation(t *testing.T) {
	ctx, db := dirEntFixture(t)
	matrixRow13(db, 1, per.InitialFieldMatrix()).ExecX(ctx)
	rows := rows61()[:1]
	got, e := rosterBasis().Project(ctx, db, rows)
	if e != nil {
		t.Fatal(e)
	}
	changedDay61(t, got)
	// 保留同一人的原工号历史，检验待入职不能拿到在职资料。
	w := &rows[0].Work
	w.Kind, w.Job, w.Segment, w.Progress, w.Valid, w.Submitted = "ENTRY", "", "", "PENDING_ARRIVAL", true, true
	if _, e = rosterBasis().Project(ctx, db, rows); e == nil {
		t.Fatal("待入职套用在职权")
	}
	rows[0].Request.State = "PENDING_ARRIVAL"
	rows[0].Grants[0].State = []string{"PENDING_ARRIVAL"}
	got, e = rosterBasis().Project(ctx, db, rows)
	if e != nil || len(got.Works) != 1 || len(got.Works[0].History) != 0 {
		t.Fatal("待入职授权", e)
	}
}

// history61 旧号不能扩大本人可见的工作和人员数。
func history61(t *testing.T, got RosterBasis) {
	t.Helper()
	first, e := got.Page(per.DailyQuery{Search: "旧号"})
	if e != nil || first.Jobs != 1 || first.Total != 1 || first.Items[0].Multiple {
		t.Fatal("泄露他司", e)
	}
}

// changedDay61 换日后不能沿用上次授权。
func changedDay61(t *testing.T, got RosterBasis) {
	t.Helper()
	if _, e := got.Page(per.DailyQuery{Day: "2027-01-02"}); e == nil {
		t.Fatal("沿用旧日授权")
	}
}
