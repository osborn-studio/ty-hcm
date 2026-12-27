// 提前结束的锁期、并发取消与生效共用正式执行链，且只能有一个结果。
package server_test

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// lockDocket45 按原单号定位本次异动登记的当前单据。
func (a *formalMove7) lockDocket45(t *testing.T, caseID string) *ent.HcmPerDocket {
	t.Helper()
	cid, err := strconv.ParseInt(caseID, 10, 64)
	if err != nil {
		t.Fatal("原单号无效", caseID)
	}
	return a.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(cid)).Order(ent.Desc(hcmperdocket.FieldID)).FirstX(a.ctx)
}

// lockEnd45 按真实双人核准创建只覆盖剩余期间的业务锁。
func (a *formalMove7) lockEnd45(t *testing.T, caseID, day string) *ent.HcmPerPeriodLock {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	d := a.lockDocket45(t, caseID)
	uid := db.User.Query().Where(user.Username(a.checker.login["username"].(string))).OnlyIDX(ctx)
	checker := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(uid)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	from, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal("锁期无效", day)
	}
	raw, digest := digestSpec(t, object{"bookId": "1", "company": "co1", "business": "MOVE", "from": day})
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("period-" + rand.Text()).
		SetRevisionNo(1).SetApprovalRef("approved-lock").SetValidFrom(from).SetSpec(raw).SetDigest(digest).
		SetState("REQUESTED").SetMakerBindingID(d.OwnerBindingID).SaveX(ctx)
	// 核准时刻先于生效准备，锁只覆盖剩余期间。
	when := time.Now().UTC().Add(-time.Second)
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(checker.ID).SetDecisionAt(when).AddVersion(1).ExecX(ctx)
	return db.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(1).SetCompanyKey("co1").SetBusinessCode("MOVE").
		SetPolicyID(p.ID).SetActivatedAt(when).SetProofKey("approved-lock").SetValidFrom(from).SetValidUntil(from.AddDate(0, 0, 1)).SaveX(ctx)
}

// blockLockedEnd45 锁期内执行先受阻，返回真实受阻回执。
func (a *formalMove7) blockLockedEnd45(t *testing.T, ready object) object {
	t.Helper()
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	b := approvalConfirm(t, a.officer, entryAction(ready, "BLOCK"))
	if b["execution"] != "BLOCKED" || b["issue"] != "PER_PERIOD_LOCK" {
		t.Fatal("锁期未按受阻处理", b["execution"], b["issue"])
	}
	return b
}

// assertPartEndAt45 核对目标段和实占按指定末日次日结束。
func (a *formalMove7) assertPartEndAt45(t *testing.T, end, reason string) {
	t.Helper()
	part := a.segment7("PART_TIME")
	seat := a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(a.ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != end || seat.State != "RELEASED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != end {
		t.Fatal(reason, part.ValidUntil, seat.State, seat.ValidUntil)
	}
}

// TestPER0045FormalEndLock 锁期先受阻，解除后重验并只按所选末日退额。
func TestPER0045FormalEndLock(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 剩余期间被锁时不能提前退额，只能先登记受阻。
	lock := a.lockEnd45(t, fmt.Sprint(sent["caseId"]), a.date7(3))
	b := a.blockLockedEnd45(t, ready)
	a.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(a.ctx)
	restored := approvalConfirm(t, a.officer, entryAction(b, "RESTORE"))
	if restored["execution"] != "READY" {
		t.Fatal("解锁后未重新待执行", restored["execution"])
	}
	got := approvalConfirm(t, a.officer, entryAction(restored, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("解锁后未按末日生效", got["execution"], got["issue"])
	}
	a.assertPartEndAt45(t, a.date7(3), "解锁生效未按末日退额")
}

// grantRace45 取消首签与确认分别由不同人授权，并装配真实密封设施。
func (a *formalMove7) grantRace45(t *testing.T) {
	t.Helper()
	a.grant7(t, a.officer, "secondment_cancel_confirm", "a")
	a.grant7(t, a.checker, "secondment_cancel", "a")
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	a.checker = perLoginHTTP(t, a.fixture, a.checker.login)
	reasonVault0016(t, a.checker)
	reasonVault0016(t, a.officer)
}

// raceRequests45 生成取消确认和到期执行两份待竞争请求。
func (a *formalMove7) raceRequests45(t *testing.T, ready object) (object, object) {
	t.Helper()
	waiting := approvalConfirm(t, a.checker, cancel0017(ready, "CANCEL"))
	closeRequest := pendingAction(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"))
	dispatch := pendingAction(t, a.officer, entryAction(waiting, "DISPATCH"))
	return closeRequest, dispatch
}

// assertRaceFinal45 终态决定唯一结果，未生效的取消或执行均不得改动原段。
func (a *formalMove7) assertRaceFinal45(t *testing.T, sent object) {
	t.Helper()
	revision, _ := strconv.ParseInt(fmt.Sprint(sent["revisionId"]), 10, 64)
	e := a.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(revision)).OnlyX(a.ctx)
	part := a.segment7("PART_TIME")
	seat := a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(a.ctx)
	if e.State == "TERMINATED" {
		if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != a.date7(4) || seat.State != "USED" {
			t.Fatal("取消成功仍改了止日或占用")
		}
		return
	}
	if e.State != "APPLIED" || seat.State != "RELEASED" || part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != a.date7(3) {
		t.Fatal("执行成功未按末日退额", e.State, part.ValidUntil, seat.State)
	}
}

// TestPER0045FormalEndRaceCancel 取消确认与执行并发只有一个成功，二者互不重复退额。
func TestPER0045FormalEndRaceCancel(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.grantRace45(t)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 3)
	closeRequest, dispatch := a.raceRequests45(t, ready)
	// 终态决定唯一结果，取消或执行不能同时成功。
	race := approvalEnv{matchEnv: &matchEnv{reader: a.officer}}
	if got := race.raceEntries([]object{closeRequest, dispatch}); !slices.Equal(got, []int{200, 409}) {
		t.Fatal("取消与执行并发返回", got)
	}
	a.assertRaceFinal45(t, sent)
}
