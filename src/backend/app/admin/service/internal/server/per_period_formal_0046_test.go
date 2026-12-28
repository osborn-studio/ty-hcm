// 追溯转全职后同时检查原单撤回和反向补办兼岗，两个流程均经正式到岗。
package server_test

import (
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"testing"
	"time"
)

// labor46 免占主岗和可用的第二岗位同属一家店，经办人另有独立撤回权。
func labor46(t *testing.T) *formalMove7 {
	t.Helper()
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "核准的短期劳务免占"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.term7(t, "relation_change")
	a.grant7(t, a.reader, "term_withdraw", "a")
	return a
}

// fullTime46 只提报原工作和新类型，批准不得借用其他原单的预占。
func (a *formalMove7) fullTime46(t *testing.T, day int) object {
	t.Helper()
	q := a.action7(day)
	q["relation"], q["occupy"] = "FULL_TIME", true
	return a.send7(t, relationChange46, q)
}

// TestPER0046FormalWithdraw 26 日补办 23 日转全职，24、25 日的短期兼岗仅预占这两天，撤回重放不多退。
func TestPER0046FormalWithdraw(t *testing.T) {
	a := labor46(t)
	a.advance7(t, 2)
	part := a.partInput7(false)
	part["effectiveOn"], part["lastDay"] = a.date7(2), a.date7(3)
	a.apply7(t, a.send7(t, postChange45, part))
	// 实际办理日、变更日、两段任职起日均不同。
	a.advance7(t, 4)
	a.reload7()
	sent := a.fullTime46(t, 1)
	db, ctx := a.db.Client, a.ctx
	held := db.HcmPerSeat.Query().Where(u.State("HELD")).Order(u.ByQuotaKey()).AllX(ctx)
	if len(held) != 2 || held[0].QuotaKey != "quota1" || held[0].ValidFrom.Format(time.DateOnly) != a.date7(1) || held[0].ValidUntil != nil || held[1].QuotaKey != "quota2" || held[1].ValidFrom.Format(time.DateOnly) != a.date7(2) || held[1].ValidUntil == nil || held[1].ValidUntil.Format(time.DateOnly) != a.date7(4) {
		t.Fatal("历史兼职预占没有精确落在两天交集")
	}
	a.withdraw46(t, sent, []int64{held[0].ID, held[1].ID})
}

// withdraw46 只看原申请的两个预占号。两次投递后同一批退额版本不再递增。
func (a *formalMove7) withdraw46(t *testing.T, sent object, ids []int64) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	q := approvalAction(sent, "WITHDRAW")
	out := approvalConfirm(t, a.reader, q)
	rows := db.HcmPerSeat.Query().Where(u.IDIn(ids...), u.State("RELEASED")).Order(u.ByID()).AllX(ctx)
	if out["revisionNo"] != "2" || len(rows) != 2 {
		t.Fatal("撤回未按修订归还两份差额")
	}
	// 回查不能再次归还，也不能把免占的历史岗位改成实占。
	a.reader.call(t, approvalPath+"change", q, 200)
	again := db.HcmPerSeat.Query().Where(u.IDIn(ids...), u.State("RELEASED")).Order(u.ByID()).AllX(ctx)
	if len(again) != 2 || rows[0].Version != again[0].Version || rows[1].Version != again[1].Version || a.axis7("RELATION").ValueKey != "LABOR" || !a.segment7("PRIMARY").SeatExempt || !a.segment7("PART_TIME").SeatExempt {
		t.Fatal("重复撤回修改了已退占用或岗位")
	}
}

// TestPER0046FormalBackfill 先转全职再补跨期兼岗，不能把劳务日的免占延长到全职日。
func TestPER0046FormalBackfill(t *testing.T) {
	a := labor46(t)
	a.advance7(t, 2)
	a.apply7(t, a.fullTime46(t, 2))
	a.reload7()
	// 兼岗两天分别属于劳务和全职。整段申请免占必须失败。
	a.reader.call(t, postChange45, a.partInput7(false), 409)
	db, ctx := a.db.Client, a.ctx
	if db.HcmPerSegment.Query().Where(s.EmploymentID(a.job.ID), s.Kind("PART_TIME")).ExistX(ctx) || db.HcmPerSeat.Query().Where(u.QuotaKey("quota2")).ExistX(ctx) {
		t.Fatal("免占跨过全职生效日")
	}
}
