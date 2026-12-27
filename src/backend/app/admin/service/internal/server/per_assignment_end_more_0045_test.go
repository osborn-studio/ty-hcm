// 越过自然止日的提前结束按正式退回或独立终止处置，不重复退额。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0045FormalEndReturn 已越过自然止日的待批申请只能退回，原占用不变。
func TestPER0045FormalEndReturn(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	// 审批拖到自然止日之后，系统不能继续批准。
	a.advance7(t, 5)
	got := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	if got["state"] != "RETURNED" {
		t.Fatal("越过自然止日未退回", got["state"], got["execution"])
	}
	part := a.segment7("PART_TIME")
	seat := a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(a.ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != a.date7(4) || seat.State != "USED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != a.date7(4) {
		t.Fatal("退回改动了原段或占用", part.ValidUntil, seat.State, seat.ValidUntil)
	}
}

// TestPER0045FormalEndExpired 已批准但越过自然止日的结束只记受阻并独立终止，保留原止日。
func TestPER0045FormalEndExpired(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	for _, act := range []string{"secondment_cancel", "secondment_cancel_confirm", "secondment_terminate"} {
		a.grant7(t, a.officer, act, "a")
	}
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	// 终止说明必须由已装配的密封设施写入，不能用明文替代。
	reasonVault0016(t, a.officer)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 5)
	// 已批准也不能越过自然止日生效，只能先登记当前受阻。
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	b := approvalConfirm(t, a.officer, entryAction(ready, "BLOCK"))
	if b["execution"] != "BLOCKED" || b["issue"] != "PER_BASIS_INVALID" {
		t.Fatal("越过自然止日未按依据失效受阻", b["execution"], b["issue"])
	}
	done := approvalConfirm(t, a.officer, endRequest(b))
	if done["execution"] != "TERMINATED" {
		t.Fatal("独立终止未完成", done["execution"], done["issue"])
	}
	part := a.segment7("PART_TIME")
	seat := a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(a.ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != a.date7(4) || seat.State != "USED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != a.date7(4) {
		t.Fatal("终止改动了自然止日或原占用", part.ValidUntil, seat.State, seat.ValidUntil)
	}
}
