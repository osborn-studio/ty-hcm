// 兼职独立占额、失权和原额冲突只在合成企业内验证。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERSecondmentPartTime 兼职另行批准岗位、份额与名额，原店继续任职。
func TestPERSecondmentPartTime(t *testing.T) {
	a := loanSetup(t)
	spec := a.loanSpec(t)
	delete(spec, "parentOccupancy")
	delete(spec, "parentSegment")
	spec["amount"], spec["share"], spec["axis"] = "0.25", "extra", "PART_TIME"
	q := a.loanSource(t, spec)
	a.partTimeSeat(t, q, "0.25")
	a.applyAdditional(t, spec, q)
	// 兼职只沿用雇佣，不挂到支援原段。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	job := db.HcmPerSegment.Query().Where(hcmpersegment.Kind("PART_TIME")).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(job.ID)).OnlyX(ctx)
	if job.ParentID != nil || job.Fte != "0.25" || seat.UnitKey != "unit2" || seat.ValidUntil == nil || !seat.ValidUntil.Equal(a.day.AddDate(0, 0, 3)) {
		t.Fatal("兼职未独立占额或占用越界")
	}
}

// partTimeSeat 接收侧明确批准有限期间使用独立单位。
func (a *transferEnv) partTimeSeat(t *testing.T, q object, amount string) {
	t.Helper()
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": "4002", "sourceKey": q["sourceKey"], "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": a.day.Format(time.DateOnly), "quota": "quota2", "unit": "unit2", "share": "extra", "amount": amount, "reserve": true})
}

// TestPERSecondmentGuards 禁止以错误原额、工资组及不完整的派出来源送审。
func TestPERSecondmentGuards(t *testing.T) {
	a := loanSetup(t)
	for _, k := range []string{"parentOccupancy", "parentSegment", "share", "amount", "payGroup", "last"} {
		spec := a.loanSpec(t)
		if k == "payGroup" {
			spec["target"].(object)[k] = "unrelated"
		} else {
			spec[k] = ""
		}
		a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
	}
	// 同一期间第二份支援不能因另起原单获得通过。
	a.loanApply(t, a.loanSpec(t))
	spec := a.loanSpec(t)
	dest := spec["target"].(object)
	dest["segmentNo"], dest["occupancy"] = "other-seg", "other-occ"
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
}

// TestPERSecondmentZero 同日零值兼职计人，独立店不会得到主职的原额。
func TestPERSecondmentZero(t *testing.T) {
	a := loanSetup(t)
	spec := a.loanSpec(t)
	delete(spec, "parentOccupancy")
	delete(spec, "parentSegment")
	spec["last"], spec["amount"], spec["share"], spec["axis"] = spec["effectiveOn"], "0", "extra", "PART_TIME"
	q := a.loanSource(t, spec)
	a.partTimeSeat(t, q, "0")
	a.applyAdditional(t, spec, q)
	// 接收店仅可见一日兼职。
	a.transferGrant(t, a.account, "roster", "b")
	page := rosterQuery(t, a.checker, object{"day": spec["last"]})
	parts, _ := page["ftePeriods"].([]any)
	if page["people"] != float64(1) || len(parts) != 1 || parts[0].(object)["value"] != "0" || parts[0].(object)["last"] != spec["last"] {
		t.Fatal("实际核准的零值或单日任职丢失")
	}
}
