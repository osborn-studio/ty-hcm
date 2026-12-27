// 跨账套核验资格按在办业务账套的自然日判断，测试使用真实雇佣和原直授。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0013CompanyDay 对调两账套的当地日，同一雇佣在首个不在册日失效，前一天仍然有效。
func TestPER0013CompanyDay(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	book := l.secondBook13(t)
	l.waitingIn13(t, book)
	// 两区相差 25 小时，给测试跨越当地午夜预留 20 分钟。
	const early, late = "Pacific/Pago_Pago", "Pacific/Kiritimati"
	day, err := orgclock.Day(time.Now().Add(20*time.Minute), early)
	ensure(t, err)
	start, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	l.verifierJob13(t, book, start.AddDate(0, 0, 1))
	t.Run("业务账已离职", func(t *testing.T) { l.verifierDay13(t, book, [2]string{early, late}, 0) })
	t.Run("业务账仍在职", func(t *testing.T) { l.verifierDay13(t, book, [2]string{late, early}, 1) })
}

// verifierDay13 另一名负责人始终有权预览，只调整与核验无关的查看项。
func (l *fieldLab13) verifierDay13(t *testing.T, book int64, zones [2]string, eligible int) {
	t.Helper()
	db, ctx := l.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmBook.UpdateOneID(l.book.ID).SetTimeZone(zones[0]).ExecX(ctx)
	db.HcmBook.UpdateOneID(book).SetTimeZone(zones[1]).ExecX(ctx)
	q := form13(t, l.checker, 0)
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, l.checker, q)
	if p["inProgress"] != float64(1) || p["eligible"] != float64(eligible) || p["blocked"] != float64(1-eligible) {
		t.Errorf("在办 %v，合格 %v，受阻 %v", p["inProgress"], p["eligible"], p["blocked"])
	}
	// 保留负责人和核验人的账号绑定，只由雇佣期间区分结果。
	if eligible == 0 {
		l.checker.call(t, fieldsPath13+"save", q, 409)
		return
	}
	save13(t, l.checker, q)
}

// verifierJob13 核验人的雇佣和主职同日结束，账号、原绑定和授权始终有效。
func (l *fieldLab13) verifierJob13(t *testing.T, book int64, until time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := l.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	s := tx.HcmPerStewardship.Query().Where(hcmperstewardship.MemberID(int64(l.ids[0]))).OnlyX(ctx)
	rev := tx.HcmPerDocket.Query().OnlyX(ctx).RevisionID
	person := tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(book).SetRevisionID(rev).SetPersonKey(s.ActorKey).
		SetPersonNo("verifier").SetDisplayName("核验人").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	// 使用库内排他止日，主职覆盖雇佣全程。
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(book).SetRevisionID(rev).SetPersonID(person.ID).SetEmploymentNo("prior").
		SetEmployerKey("A").SetRelationKind("full").SetRelationProof("employment").SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).
		SetValidFrom(until.AddDate(-1, 0, 0)).SetValidUntil(until).SetExitRef("approved-exit").SaveX(ctx)
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(book).SetRevisionID(rev).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetValidUntil(until).SetKind("PRIMARY").SetSegmentNo("prior").SetOrgID(4001).
		SetWorksiteKey("S1").SetSiteZone(l.book.TimeZone).SetPositionKey("post1").SetShareKey("prior").SetFte("1").
		SetQuotaKey("prior").SetOccupancyKey("prior").SetPayGroup("pay1").SetPayorKey("A").SetCurrency("CNY").SetProofRef("approved").ExecX(ctx)
	ensure(t, tx.Commit())
}
