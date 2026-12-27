// 越过自然止日的提前结束按正式退回或独立终止处置，不重复退额。
package server_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// assertReturnReplay45 同一退回请求重发只回读原结果。
func (a *formalMove7) assertReturnReplay45(t *testing.T, change, got object) {
	t.Helper()
	if again := a.checker.call(t, approvalPath+"change", change, 200); again["revisionId"] != got["revisionId"] || again["state"] != got["state"] {
		t.Fatal("退回请求重放结果不一致", again, got)
	}
}

// assertReturned45 原修订已退回并另开草稿，正式路径不写执行结果。
func (a *formalMove7) assertReturned45(t *testing.T, sent, got object) {
	t.Helper()
	oldID, err := strconv.ParseInt(fmt.Sprint(sent["revisionId"]), 10, 64)
	if err != nil {
		t.Fatal("原修订号无效", sent["revisionId"])
	}
	old := a.db.Client.HcmRevision.GetX(a.ctx, oldID)
	if old.ApprovalState != "RETURNED" || old.DecisionReason == nil || *old.DecisionReason == "" || got["state"] != "DRAFT" ||
		got["revisionNo"] != "2" || got["execution"] != "" {
		t.Fatal("越过自然止日未退回", old.ApprovalState, got["state"], got["revisionNo"], got["execution"])
	}
}

// assertPartHeld45 退回或终止都不得改写原段止日或原占用。
func (a *formalMove7) assertPartHeld45(t *testing.T, end, reason string) {
	t.Helper()
	part := a.segment7("PART_TIME")
	seat := a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(a.ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != end || seat.State != "USED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != end {
		t.Fatal(reason, part.ValidUntil, seat.State, seat.ValidUntil)
	}
}

// grantEnd45 独立授予处置和终止权限，并用真实密封设施写入终止说明。
func (a *formalMove7) grantEnd45(t *testing.T) {
	t.Helper()
	for _, act := range []string{"secondment_cancel", "secondment_cancel_confirm", "secondment_terminate"} {
		a.grant7(t, a.officer, act, "a")
	}
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	reasonVault0016(t, a.officer)
}

// TestPER0045FormalEndReturn 已越过自然止日的待批申请只能退回，原占用不变。
func TestPER0045FormalEndReturn(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	// 审批拖到自然止日之后，系统不能继续批准。
	a.advance7(t, 5)
	change := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	got := a.checker.call(t, approvalPath+"change", change, 200)
	a.assertReturnReplay45(t, change, got)
	a.assertReturned45(t, sent, got)
	a.assertPartHeld45(t, a.date7(4), "退回改动了原段或占用")
}

// TestPER0045FormalEndExpired 已批准但越过自然止日的结束只记受阻并独立终止，保留原止日。
func TestPER0045FormalEndExpired(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.grantEnd45(t)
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
	a.assertPartHeld45(t, a.date7(4), "终止改动了自然止日或原占用")
}
