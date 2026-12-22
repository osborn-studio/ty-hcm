// 业务来源和名额在同一受理事务登记，但不取决于是否需要预占。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERApprovalClaim 不预占也要锁定同一业务来源，撤回后只关闭本单一次。
func TestPERApprovalClaim(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, false)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := approvalAction(saved, "SUBMIT")
	out := approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c, err := db.HcmPerClaim.Query().Only(ctx)
	if err != nil || c.State != "OPEN" || c.SourceSystem != "ext" || c.SourceKind != "ENTRY" || c.SourceKey != "row-a" || c.SourceVersion != "1" || len(c.Digest) != 64 {
		t.Fatal("送审未按核准来源登记唯一在办行", err)
	}
	// 撤回重放不可重复释放，更不能合成名额。
	q = approvalAction(out, "WITHDRAW")
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	after := db.HcmPerClaim.Query().OnlyX(ctx)
	if after.ID != c.ID || after.State != "RELEASED" || after.ClosedAt == nil || after.Version != c.Version+1 || db.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("来源释放没有与撤回一致")
	}
}
