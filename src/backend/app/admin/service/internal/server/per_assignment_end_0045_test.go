// 提前结束兼岗和支援只走正式入口，边界、退额和重放均按真实原单核对。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

const (
	// 正式提前结束的预览和提交路径。
	postEnd45        = "enterprise-personnel/assignments/end"
	postEndPreview45 = "enterprise-personnel/assignments/end/preview"
)

// end45 只提交已选定的段、末日和期望工作版本。
func (a *formalMove7) end45(segment, last string) object {
	return object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(a.job.Version), "segmentNo": segment, "lastDay": last, "reason": "根据实际工作安排提前结束"}
}

// partEnd45 建一份有自然止日的同店兼岗并真实生效。
func (a *formalMove7) partEnd45(t *testing.T) (object, string) {
	t.Helper()
	in := a.partInput7(true)
	in["lastDay"] = a.date7(3)
	sent := a.send7(t, postChange45, in)
	a.apply7(t, sent)
	return sent, a.segment7("PART_TIME").SegmentNo
}

// TestPER0045FormalEnd 当日离场可按所选末日生效，末日早于提交或达到原止日均拒绝。
func TestPER0045FormalEnd(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	// 早于提交当天、等于或越过原止日都不能作为提前结束。
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(1)), 409)
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(3)), 409)
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 409)
	// 预览必须返回原止日、所选末日和将退回的日期。
	q := a.end45(segment, a.date7(2))
	view := a.reader.call(t, postEndPreview45, q, 200)
	if view["originalLast"] != a.date7(3) || view["lastDay"] != a.date7(2) || view["segmentNo"] != segment {
		t.Fatal("预览原止日或末日错误", view)
	}
	sent := a.send7(t, postEnd45, q)
	t.Log("正式异动终审")
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	t.Log("正式异动到期执行")
	dispatch := entryAction(ready, "DISPATCH")
	got := approvalConfirm(t, a.officer, dispatch)
	if got["execution"] != "APPLIED" {
		t.Fatal("提前结束未在末日生效", got["execution"], got["issue"])
	}
	// 重放只回读同一执行，不重复退额或改段。
	db, ctx := a.db.Client, a.ctx
	part := a.segment7("PART_TIME")
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format(time.DateOnly) != a.date7(3) || seat.State != "RELEASED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != a.date7(3) {
		t.Fatal("提前结束未按所选末日退额", part.ValidUntil, seat.State, seat.ValidUntil)
	}
	version := seat.Version
	a.officer.call(t, approvalPath+"change", dispatch, 200)
	if got := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx); got.Version != version || got.State != "RELEASED" {
		t.Fatal("重放重复释放占用")
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).CountX(ctx) != 1 || db.HcmPerSegment.Query().Where(hcmpersegment.ID(part.ID)).CountX(ctx) != 1 {
		t.Fatal("提前结束制造了新行")
	}
}
