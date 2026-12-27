// 原岗满编或仍有空位都不得把换组视为新增一人，生效时同单位接续。
package server_test

import (
	"fmt"
	"testing"
	"time"

	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0044SamePostFull 只有一个单位，原岗已经占满时仍可同店同岗换组。
func TestPER0044SamePostFull(t *testing.T) { samePost44(t, 1) }

// TestPER0044SamePostSpare 有余量时也不多预占，交接前后均只有一份实占。
func TestPER0044SamePostSpare(t *testing.T) { samePost44(t, 2) }

// samePost44 先按两期额度真实到岗，再以当日第二期原单位换组。
func samePost44(t *testing.T, capacity int32) {
	t.Helper()
	s, a := paidSlices44(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if capacity > 1 {
		db.HcmPerCapacity.Update().Where(c.ValidFrom(a.day)).SetLimitCount(capacity).AddVersion(1).ExecX(ctx)
	}
	old := db.HcmPerSeat.Query().Where(u.ValidFrom(a.day)).OnlyX(ctx)
	sent := s.sentMove44(t, a.samePostInput44(t, s))
	if db.HcmPerSeat.Query().Where(u.State("HELD")).ExistX(ctx) || db.HcmPerSeat.GetX(ctx, old.ID).Version != old.Version {
		t.Fatal("同岗换组额外预占或提前释放原实占")
	}
	// 实际确认后，新主岗仍只持有原编制单位。
	s.groupResult47(t, sent, "MONTH")
	current := db.HcmPerSegment.Query().Where(j.Kind("PRIMARY"), j.ValidUntilIsNil()).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(u.State("USED"), u.ValidUntilIsNil()).OnlyX(ctx)
	if seat.SegmentID == nil || *seat.SegmentID != current.ID || seat.UnitKey != old.UnitKey || seat.ShareKey != old.ShareKey || seat.QuotaKey != old.QuotaKey || !seat.ValidFrom.Equal(a.day) {
		t.Fatal("换组没有沿用原岗位单位")
	}
}

// paidSlices44 原额从正式容量及多片到岗取得，原待遇按核准的小时或月薪组合登记。
func paidSlices44(t *testing.T) (*salary47, *transferEnv) {
	t.Helper()
	a := &transferEnv{termEnv: prepareTermCatalog(t, groupItems47)}
	a.arriveInSlices48(t, false)
	a.job = a.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).EmploymentNo
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	// 原岗位仍在同一家店，复核该店的调动和批准权限。
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.account, "transfer_approve", "a")
	a.call(t, transferPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	s := &salary47{termEnv: a.termEnv, officer: a.recoveryAgent(t)}
	s.officer = perLoginHTTP(t, a.fixture, s.officer.login)
	s.vault = moveVault47(t, a.reader, a.checker, s.officer).Reader(1, "SALARY", 1)
	s.seed47(t)
	return s, a
}

// samePostInput44 新原件引用原岗和相同名额，不给客户端决定实际占用单位。
func (a *transferEnv) samePostInput44(t *testing.T, s *salary47) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	prior := db.HcmPerSegment.Query().OnlyX(ctx)
	dst := a.destination("co1")
	dst["store"], dst["object"], dst["worksite"] = "4001", "a", prior.WorksiteKey
	dst["quota"], dst["position"] = prior.QuotaKey, prior.PositionKey
	target := (storeRoute15{"TRANSFER", true}).source(t, a, dst)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": "4001", "sourceKey": target["sourceKey"], "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": a.day.Format(time.DateOnly), "quota": prior.QuotaKey, "unit": "1", "share": prior.ShareKey, "amount": prior.Fte, "reserve": true})
	q := a.transferInput48(t, target)
	q["payPolicyKey"] = s.newPayPolicy47(t, "MONTH", "CNY")
	return q
}
