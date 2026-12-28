// 正式发单和调入在同一接收公司争最后一个五位工号。
package server_test

import (
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"testing"
)

// TestPER0048FormalLastNumber 两个不同自然人、足额编制，只交换真正提交送审的先后。
func TestPER0048FormalLastNumber(t *testing.T) {
	t.Run("调入先送", func(t *testing.T) { lastNumber48(t, true) })
	t.Run("入职先送", func(t *testing.T) { lastNumber48(t, false) })
}

// lastNumber48 胜方审批前先核预留，另一方收到冲突且保留十项核验。
func lastNumber48(t *testing.T, transferFirst bool) {
	a := companyFrom48(t, 99999)
	a.advance7(t, 0)
	v := a.fillFormal0037(t, formalApplicant0037{Company: "co2", Entry: a.date7(1)})
	a.nextDayStart7(t)
	transfer := a.reader.call(t, movePath44, a.companyMove48(), 200)
	reviews := v.reviewSet0037(t)
	first, other := transfer, v.draft
	if !transferFirst {
		first, other = other, first
	}
	// 败方使用竞争前的真实预览提交，核对锁内重读。
	second := pendingAction(t, a.reader, approvalAction(other, "SUBMIT"))
	sent := approvalConfirm(t, a.reader, approvalAction(first, "SUBMIT"))
	a.reader.call(t, approvalPath+"change", second, 409)
	if reviews != v.reviewSet0037(t) {
		t.Fatal("争末号破坏已核材料")
	}
	a.reserveLast48(t, perContentionCaseID(t, approvalAction(first, "SUBMIT")))
	a.finishLast48(t, v, sent, transferFirst)
}

// finishLast48 审批与实办都按胜方实际流程执行。
func (a *formalMove7) finishLast48(t *testing.T, v *intake0035, sent object, transferFirst bool) {
	if transferFirst {
		a.apply7(t, sent)
	} else {
		v.view(t, v.checker, sent)
		a.arrive0037(t, v, approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE")))
	}
	a.checkLast48(t, transferFirst)
}

// reserveLast48 预留必须和唯一编制归同一修订，未批准前两家工作均不得切段。
func (a *formalMove7) reserveLast48(t *testing.T, id int64) {
	db, ctx := a.db.Client, a.ctx
	series := db.HcmPerSeries.Query().Where(s.CompanyKey("co2")).OnlyX(ctx)
	hold := db.HcmPerNumberHold.Query().Where(h.SeriesID(series.ID)).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(u.QuotaKey("quota2")).OnlyX(ctx)
	if hold.CaseID != id || hold.State != "RESERVED" || hold.RevisionID != seat.RevisionID || seat.State != "HELD" || series.VerifiedMax != 99998 ||
		db.HcmPerStaffOwner.Query().Where(o.CompanyKey("co2")).ExistX(ctx) || a.segment7("PRIMARY").ValidUntil != nil {
		t.Fatal("败方占号、扣编或调出工作提前结束")
	}
}

// checkLast48 正式执行及重放只发一次末号，未赢得调入的一方仍在原公司工作。
func (a *formalMove7) checkLast48(t *testing.T, transferFirst bool) {
	db, ctx := a.db.Client, a.ctx
	series := db.HcmPerSeries.Query().Where(s.CompanyKey("co2")).OnlyX(ctx)
	hold := db.HcmPerNumberHold.Query().Where(h.SeriesID(series.ID)).OnlyX(ctx)
	owner := db.HcmPerStaffOwner.Query().Where(o.CompanyKey("co2")).OnlyX(ctx)
	old := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	if series.State != "RECHECK" || series.VerifiedMax != 99999 || db.HcmPerCounter.GetX(ctx, series.CounterID).NextValue != 100000 ||
		hold.State != "USED" || hold.OwnerID == nil || *hold.OwnerID != owner.ID || owner.StaffNo != "NT99999" || (old.ValidUntil != nil) != transferFirst {
		t.Fatal("末号、停收或原工作状态错误")
	}
}
