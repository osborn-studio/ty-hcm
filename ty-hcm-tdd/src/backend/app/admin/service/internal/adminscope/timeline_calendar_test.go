// 管理时段自然日与撤销验收：业务日按账套时区换算，撤销和企业到期只缩短覆盖。
package adminscope_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/continuity"
)

// calendarCase 指定成员范围业务日及预期覆盖端点。
type calendarCase struct {
	name       string    // 用例名
	from, to   time.Time // 成员范围业务日
	start, end time.Time // 预期覆盖端点
}

// calendarCases 覆盖首日尚未开始、末日当日结束和自然日完全过去。
var calendarCases = []calendarCase{
	{name: "首日在账套时区尚未开始", from: date(2026, 12, 18), to: date(2026, 12, 19), start: hour(6), end: at.Add(day)},
	{name: "末日次日零点结束", to: date(2026, 12, 17), start: at, end: hour(6)},
	{name: "业务日已过去", to: date(2026, 12, 16), start: at, end: at},
}

// TestTimelineCalendar 成员范围自然日按账套 IANA 时区参与时间交集。
func TestTimelineCalendar(t *testing.T) {
	each(t, calendarCases, func(c calendarCase) string { return c.name }, func(t *testing.T, c calendarCase) {
		f := newTimeline(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		chain := chain{from: c.from, to: c.to}
		if c.from.IsZero() {
			chain.from = date(2000, 1, 1)
		}
		f.seed(b, chain)
		got, err := f.timeline()
		expect(t, err, nil)
		want := []continuity.Window{}
		if c.end.After(c.start) {
			want = append(want, f.cover(b, f.actor, c.start, c.end))
		}
		if !sameWindows(got, want) {
			t.Fatalf("得到 %+v，预期 %+v", got, want)
		}
	})
}

// revokedCase 指定三段证据中哪一段在两小时后撤销。
type revokedCase struct {
	name string // 用例名
	c    chain  // 证据链形态
}

// revokedCases 分配、授权和成员范围的预约撤销均须提前实际终点。
var revokedCases = []revokedCase{
	{name: "分配撤销", c: chain{assign: span{revoked: ptr(hour(2))}}},
	{name: "授权撤销", c: chain{grant: span{revoked: ptr(hour(2))}}},
	{name: "成员范围撤销", c: chain{scope: span{revoked: ptr(hour(2))}}},
}

// TestTimelineRevoked 任一证据的撤销时刻更早时以撤销时刻为不含终点。
func TestTimelineRevoked(t *testing.T) {
	each(t, revokedCases, func(c revokedCase) string { return c.name }, func(t *testing.T, c revokedCase) {
		f := newTimeline(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		f.seed(b, c.c)
		got, err := f.timeline()
		expect(t, err, nil)
		want := []continuity.Window{f.cover(b, f.actor, at, hour(2))}
		if !sameWindows(got, want) {
			t.Fatalf("得到 %+v，预期 %+v", got, want)
		}
	})
}

// TestTimelineTenantExpiry 企业未来到期截断所有当前及预约管理覆盖。
func TestTimelineTenantExpiry(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{assign: span{from: hour(2)}})
	f.client.Tenant.UpdateOneID(f.tenant).SetExpiredAt(hour(5)).ExecX(f.system())
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, hour(2), hour(5))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}
