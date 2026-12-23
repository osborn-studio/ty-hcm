// P08、P19、P23 以真实兼职流程核对份额冲突、月界、夏令时和零值。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERAcceptanceP08CredentialOverlap 同雇佣同份额的兼职凭据不得重叠生效。
func TestPERAcceptanceP08CredentialOverlap(t *testing.T) {
	a := loanSetup(t)
	spec := acceptanceCalendarPartSpec(t, a, a.day, "1")
	q := a.loanSource(t, spec)
	acceptanceCalendarSeat(t, a, spec, q)
	a.reader.call(t, loanPath+"create", q, 409)
	acceptanceCalendarOriginal(t, a)
}

// TestPERAcceptanceP23MissingShare 缺份额不得生效，也不得查回为核准零值。
func TestPERAcceptanceP23MissingShare(t *testing.T) {
	a := loanSetup(t)
	spec := acceptanceCalendarPartSpec(t, a, a.day, "")
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
	acceptanceCalendarOriginal(t, a)
}

// TestPERAcceptanceP19P23MonthBoundary 月末单日只进入原月份，不漏日也不跨月重计。
func TestPERAcceptanceP19P23MonthBoundary(t *testing.T) {
	first := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	a := acceptanceCalendarSetup(t, first)
	acceptanceCalendarPart(t, a, day, "0.25")
	page := rosterQuery(t, a.checker, object{"month": "2026-10", "grain": "SEGMENT"})
	acceptanceCalendarSingle(t, page, day, "0.25")
	next := rosterQuery(t, a.checker, object{"month": "2026-11", "grain": "SEGMENT"})
	if sizeOf(next["items"]) != 0 || sizeOf(next["ftePeriods"]) != 0 {
		t.Fatal("月末单日任职被计入次月")
	}
}

// TestPERAcceptanceP23DaylightZero 海外夏令时切换日的真实零值恰好有效一天。
func TestPERAcceptanceP23DaylightZero(t *testing.T) {
	day := acceptanceCalendarFallback()
	a := acceptanceCalendarSetup(t, day.AddDate(0, -1, 0))
	acceptanceCalendarPart(t, a, day, "0")
	acceptanceCalendarZone(t, a, day)
	// 切换日前后分别查空，切换日本身必须保留真实零值。
	before := object{"day": day.AddDate(0, 0, -1).Format(time.DateOnly), "grain": "SEGMENT"}
	if sizeOf(rosterQuery(t, a.checker, before)["items"]) != 0 {
		t.Fatal("夏令时切换前已出现单日兼职")
	}
	page := rosterQuery(t, a.checker, object{"day": day.Format(time.DateOnly), "grain": "SEGMENT"})
	acceptanceCalendarSingle(t, page, day, "0")
	after := object{"day": day.AddDate(0, 0, 1).Format(time.DateOnly), "grain": "SEGMENT"}
	if sizeOf(rosterQuery(t, a.checker, after)["items"]) != 0 {
		t.Fatal("夏令时切换后仍保留单日兼职")
	}
}

// acceptanceCalendarPartSpec 构造独立兼职，不带借调父段或父占用凭据。
func acceptanceCalendarPartSpec(t *testing.T, a *transferEnv, day time.Time, amount string) object {
	t.Helper()
	spec := a.loanSpec(t)
	delete(spec, "parentOccupancy")
	delete(spec, "parentSegment")
	spec["effectiveOn"], spec["last"] = day.Format(time.DateOnly), day.Format(time.DateOnly)
	spec["amount"], spec["share"], spec["axis"] = amount, "extra", "PART_TIME"
	if amount == "1" {
		spec["share"] = "share1"
	}
	// 海外兼职统一落入纽约时区，用于后续夏令时核验。
	spec["target"].(object)["zone"] = "America/New_York"
	return spec
}

// acceptanceCalendarSeat 为兼职提供与申请完全一致的独立名额批准件。
func acceptanceCalendarSeat(t *testing.T, a *transferEnv, spec, q object) {
	t.Helper()
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": "4002",
		"sourceKey": q["sourceKey"], "sourceVersion": "1", "segmentNo": "segment-02", "arrivalDate": spec["effectiveOn"],
		"quota": "quota2", "unit": "unit2", "share": spec["share"], "amount": spec["amount"], "reserve": true})
}

// acceptanceCalendarPart 兼职从真实受理、独立批准到派发完整生效。
func acceptanceCalendarPart(t *testing.T, a *transferEnv, day time.Time, amount string) {
	t.Helper()
	spec := acceptanceCalendarPartSpec(t, a, day, amount)
	q := a.loanSource(t, spec)
	acceptanceCalendarSeat(t, a, spec, q)
	a.applyAdditional(t, spec, q)
}

// acceptanceCalendarOriginal 冲突或缺值后，服务只查回原主职和原份额一。
func acceptanceCalendarOriginal(t *testing.T, a *transferEnv) {
	t.Helper()
	page := rosterQuery(t, a.reader, object{"day": a.day.Format(time.DateOnly), "grain": "SEGMENT"})
	parts, _ := page["ftePeriods"].([]any)
	if page["people"] != float64(1) || page["employments"] != float64(1) || page["segments"] != float64(1) {
		t.Fatal("被拒绝的兼职改变了正式计数")
	}
	if oneRoster(t, page)["kind"] != "PRIMARY" || len(parts) != 1 || parts[0].(object)["value"] != "1" {
		t.Fatal("缺份额被补零或重叠凭据被采用")
	}
}

// acceptanceCalendarSingle 单日行、三项计数和 FTE 区间必须完全一致。
func acceptanceCalendarSingle(t *testing.T, page object, day time.Time, amount string) {
	t.Helper()
	parts, _ := page["ftePeriods"].([]any)
	if page["people"] != float64(1) || page["employments"] != float64(1) || page["segments"] != float64(1) {
		t.Fatal("单日兼职的人员、雇佣或段数错误")
	}
	// 人员计数正确后，再核对兼职类型及唯一份额区间。
	row := oneRoster(t, page)
	if row["kind"] != "PART_TIME" || len(parts) != 1 {
		t.Fatal("单日兼职行或份额期间缺失")
	}
	part := parts[0].(object)
	if part["value"] != amount || part["first"] != day.Format(time.DateOnly) || part["last"] != day.Format(time.DateOnly) {
		t.Fatal("真实零值或单日边界未按原核准结果查回")
	}
}

// acceptanceCalendarSetup 历史入职及后续兼职均使用真实接口和独立授权。
func acceptanceCalendarSetup(t *testing.T, first time.Time) *transferEnv {
	t.Helper()
	x := approvalAt(t, loanItems, "4001")
	id := x.db.Client.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	a := &transferEnv{termEnv: &termEnv{approvalEnv: x, day: first, userID: id}}
	a.history(t)
	// 历史名册使用原始 time.Time，保留夹具所需的时区与日期。
	priorRosterSample(t, x, first)
	a.job = x.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).EmploymentNo
	a.receivingOrg(t)
	a.rights(t, true)
	a.allowPeriod(t, "", "")
	acceptanceCalendarGrants(t, a)
	return a
}

// acceptanceCalendarGrants 复用既有调动授权，仅补兼职及接收店名册权限。
func acceptanceCalendarGrants(t *testing.T, a *transferEnv) {
	t.Helper()
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "secondment", store)
		a.transferGrant(t, a.account, "secondment_approve", store)
	}
	a.transferGrant(t, a.account, "roster", "b")
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	a.call(t, loanPath+"publish", q, 200)
}

// acceptanceCalendarFallback 返回最近已经过去的纽约冬令时切换星期日。
func acceptanceCalendarFallback() time.Time {
	now, year := time.Now(), time.Now().Year()
	day := acceptanceCalendarSunday(year)
	if day.After(now) {
		day = acceptanceCalendarSunday(year - 1)
	}
	return day
}

// acceptanceCalendarSunday 计算指定年份十一月首个星期日，使用纯业务日期。
func acceptanceCalendarSunday(year int) time.Time {
	day := time.Date(year, time.November, 1, 0, 0, 0, 0, time.UTC)
	for day.Weekday() != time.Sunday {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

// acceptanceCalendarZone 确认样本确为切换日，且持久段只含当地一个业务日。
func acceptanceCalendarZone(t *testing.T, a *transferEnv, day time.Time) {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	ensure(t, err)
	at := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	next := at.AddDate(0, 0, 1)
	// 回拨必须比较当地切换日与次日午夜，实际间隔为二十五小时。
	if next.Sub(at) != 25*time.Hour {
		t.Fatal("日历样本不是纽约夏令时回拨日", next.Sub(at))
	}
	// 数据库保留业务日期，实际工作地时区必须是纽约。
	row := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.Kind("PART_TIME")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if row.SiteZone != "America/New_York" || !row.ValidFrom.Equal(day) || row.ValidUntil == nil || !row.ValidUntil.Equal(day.AddDate(0, 0, 1)) {
		t.Fatal("夏令时单日的时区或排他截止日错误")
	}
}
