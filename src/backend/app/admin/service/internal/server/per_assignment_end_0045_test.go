// 提前结束兼岗和支援只走正式入口，边界、退额和重放均按真实原单核对。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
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

// endReady45 办成有自然止日的同店兼岗并停在提交日第 2 天。
func endReady45(t *testing.T) (*formalMove7, string) {
	t.Helper()
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	return a, segment
}

// previewEnd45 发送真实预览并核对原止日、末日和段号。
func (a *formalMove7) previewEnd45(t *testing.T, q object, original, last string) object {
	t.Helper()
	view := a.reader.call(t, postEndPreview45, q, 200)
	if view["originalLast"] != original || view["lastDay"] != last || view["segmentNo"] != q["segmentNo"] {
		t.Fatal("预览原止日或末日错误", view)
	}
	return view
}

// finishEnd45 提交提前结束并完成终审与到期确认，返回确认请求和回执。
func (a *formalMove7) finishEnd45(t *testing.T, q object) (object, object) {
	t.Helper()
	sent := a.send7(t, postEnd45, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	dispatch := entryAction(ready, "DISPATCH")
	return dispatch, approvalConfirm(t, a.officer, dispatch)
}

// assertPartEnd45 核对目标段和实占按所选末日次日结束，重放不再释放。
func (a *formalMove7) assertPartEnd45(t *testing.T, part *ent.HcmPerSegment, end string, dispatch object) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	got := db.HcmPerSegment.GetX(ctx, part.ID)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx)
	if got.ValidUntil == nil || got.ValidUntil.Format(time.DateOnly) != end || seat.State != "RELEASED" || seat.ValidUntil == nil || seat.ValidUntil.Format(time.DateOnly) != end {
		t.Fatal("提前结束未按所选末日退额", got.ValidUntil, seat.State, seat.ValidUntil)
	}
	// 重放只回读同一执行，不重复退额或改段。
	version := seat.Version
	a.officer.call(t, approvalPath+"change", dispatch, 200)
	if again := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx); again.Version != version || again.State != "RELEASED" {
		t.Fatal("重放重复释放占用")
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).CountX(ctx) != 1 || db.HcmPerSegment.Query().Where(hcmpersegment.ID(part.ID)).CountX(ctx) != 1 {
		t.Fatal("提前结束制造了新行")
	}
}

// TestPER0045FormalEnd 当日离场可按所选末日生效，末日早于提交或达到原止日均拒绝。
func TestPER0045FormalEnd(t *testing.T) {
	a, segment := endReady45(t)
	// 早于提交当天、等于或越过原止日都不能作为提前结束。
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(1)), 409)
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(3)), 409)
	a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 409)
	// 预览必须返回原止日、所选末日和将退回的日期。
	q := a.end45(segment, a.date7(2))
	a.previewEnd45(t, q, a.date7(3), a.date7(2))
	dispatch, got := a.finishEnd45(t, q)
	if got["execution"] != "APPLIED" {
		t.Fatal("提前结束未在末日生效", got["execution"], got["issue"])
	}
	a.assertPartEnd45(t, a.segment7("PART_TIME"), a.date7(3), dispatch)
}
