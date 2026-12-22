// 授权来源有效期求交的纯逻辑测试，覆盖交集、时限边界、时区表示、预约撤回和输入只读。
package grantwindow

import (
	"slices"
	"testing"
	"time"
)

// base 是合成的起点时刻，用例不依赖真实时钟。
var base = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

// hour 返回 base 之后第 n 小时的时刻。
func hour(n int) time.Time {
	return base.Add(time.Duration(n) * time.Hour)
}

// moment 解析 RFC3339 时刻，用于以别的时区书写同一个瞬时。
func moment(t *testing.T, iso string) time.Time {
	t.Helper()
	// 夹具本身写错时直接终止用例。
	parsed, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		t.Fatalf("夹具时刻 %q 无法解析：%v", iso, err)
	}
	return parsed
}

// during 构造 from 到 until 的一段授权时段，左闭右开。
func during(from, until time.Time) Span {
	return Span{From: from, Until: until}
}

// withdrawn 构造在 revoked 时刻被撤回的授权时段。
func withdrawn(from, until, revoked time.Time) Span {
	return Span{From: from, Until: until, RevokedAt: &revoked}
}

// named 是能报出用例名并独立运行为子测试的用例。
type named interface {
	name() string     // 用例名。
	run(t *testing.T) // 以子测试方式运行。
}

// runCases 把一组用例逐条作为子测试运行。
func runCases[T named](t *testing.T, cases []T) {
	t.Helper()
	// 每条用例独立成子测试，失败时可以直接定位。
	for _, c := range cases {
		t.Run(c.name(), c.run)
	}
}

// snapshot 深拷贝一组时段，撤回时刻指向的值另行复制，避免与原时段共享指针。
func snapshot(parts []Span) []Span {
	copied := slices.Clone(parts)
	// 逐段复制撤回时刻。
	for i := range copied {
		// 只复制确实给出撤回时刻的段。
		if copied[i].RevokedAt != nil {
			at := *copied[i].RevokedAt
			copied[i].RevokedAt = &at
		}
	}
	return copied
}

// originalStamp 比较入参是否被修改，要求时区和单调时钟字段也原样保留。
type originalStamp time.Time

// sameRevoked 判别两个撤回时刻是否同为空或指向完全相同的值。
func sameRevoked(a, b *time.Time) bool {
	// 同为空视为相同，只有一个为空视为不同。
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	}
	// 这里要发现任何改动，所以逐字段比较。
	return originalStamp(*a) == originalStamp(*b)
}

// same 判定两组时段是否逐项完全相同，含顺序、时刻的全部字段和撤回时刻指向的值。
func same(got, want []Span) bool {
	return slices.EqualFunc(got, want, func(a, b Span) bool {
		return originalStamp(a.From) == originalStamp(b.From) && originalStamp(a.Until) == originalStamp(b.Until) && sameRevoked(a.RevokedAt, b.RevokedAt)
	})
}

// matches 判定结果是否符合期望：不存在时须为零值，存在时须瞬时相同、撤回时刻为空并以 UTC 表示。
func matches(got, want Span, ok bool) bool {
	// 不存在有效交集时只接受零值。
	if !ok {
		return got == (Span{})
	}
	// 存在时核对瞬时、撤回时刻和 UTC 表示。
	return got.RevokedAt == nil && got.From.Equal(want.From) && got.Until.Equal(want.Until) &&
		got.From.Location() == time.UTC && got.Until.Location() == time.UTC
}

// verdict 是一次判定共用的入参和期望，求交和命中判定都用它核对结果。
type verdict struct {
	label string // 用例名。
	parts []Span // 各来源的授权时段。
	want  Span   // 期望的交集，不存在时为零值。
	ok    bool   // 是否存在有效的交集。
}

// name 返回用例名。
func (c verdict) name() string {
	return c.label
}

// verify 核对判定结果：结果与期望一致，且入参的切片和指针未被修改。
func (c verdict) verify(t *testing.T, got Span, ok bool, before []Span) {
	t.Helper()
	// 结果须符合期望，无论成败入参都不得被修改。
	if ok != c.ok || !matches(got, c.want, c.ok) || !same(c.parts, before) {
		t.Errorf("期望 %+v（存在 %t），实际 %+v（存在 %t），入参原样 %t，各段 %+v",
			c.want, c.ok, got, ok, same(c.parts, before), c.parts)
	}
}

// boundsCase 是一次求交。
type boundsCase struct {
	verdict // 共用的入参和期望。
}

// run 调用 Bounds 并核对结果。
func (c boundsCase) run(t *testing.T) {
	t.Helper()
	// 判定前留下深拷贝，供事后比对。
	before := snapshot(c.parts)
	got, ok := Bounds(c.parts)
	c.verify(t, got, ok, before)
}

// intersected 以用例名、期望交集和各时段构造一条期望存在交集的求交用例。
func intersected(name string, want Span, parts ...Span) boundsCase {
	return boundsCase{verdict{label: name, parts: parts, want: want, ok: true}}
}

// disjoint 以用例名和各时段构造一条期望没有交集的求交用例。
func disjoint(name string, parts ...Span) boundsCase {
	return boundsCase{verdict{label: name, parts: parts}}
}

// 多来源求交：起点取最晚、终点取最早，与给入顺序无关。
func TestBoundsIntersection(t *testing.T) {
	runCases(t, []boundsCase{
		intersected("single_source", during(hour(0), hour(8)), during(hour(0), hour(8))),
		intersected("three_sources", during(hour(2), hour(6)),
			during(hour(0), hour(8)), during(hour(2), hour(6)), during(hour(1), hour(7))),
		intersected("out_of_order", during(hour(2), hour(6)),
			during(hour(1), hour(7)), during(hour(2), hour(6)), during(hour(0), hour(8))),
		intersected("nested", during(hour(3), hour(4)), during(hour(0), hour(8)), during(hour(3), hour(4))),
		intersected("one_nanosecond", during(hour(2), hour(2).Add(time.Nanosecond)),
			during(hour(0), hour(8)), during(hour(2), hour(2).Add(time.Nanosecond))),
	})
}

// 没有来源、必填项为零值、倒序、空交集和首尾相接都返回零值与 false。
func TestBoundsEmpty(t *testing.T) {
	runCases(t, []boundsCase{
		disjoint("no_input"),
		disjoint("empty_input", []Span{}...),
		disjoint("zero_from", during(time.Time{}, hour(8))),
		disjoint("zero_until", during(hour(0), time.Time{})),
		disjoint("zero_bounds", during(time.Time{}, time.Time{})),
		disjoint("reversed", during(hour(8), hour(0))),
		disjoint("empty_span", during(hour(3), hour(3))),
		disjoint("gap", during(hour(0), hour(2)), during(hour(3), hour(5))),
		disjoint("touching", during(hour(0), hour(2)), during(hour(2), hour(4))),
		disjoint("touching_out_of_order", during(hour(2), hour(4)), during(hour(0), hour(2))),
		disjoint("invalid_among_valid", during(hour(0), hour(8)), during(hour(2), time.Time{})),
		disjoint("withdrawn_reservation_among_valid", during(hour(0), hour(8)), withdrawn(hour(2), hour(6), hour(1))),
	})
}

// 撤回时刻早于截止时把终点提前到撤回时刻；不晚于起点表示预约撤回，没有任何有效时段。
func TestBoundsRevocation(t *testing.T) {
	runCases(t, []boundsCase{
		intersected("cut_at_revocation", during(hour(0), hour(3)), withdrawn(hour(0), hour(8), hour(3))),
		intersected("revoked_at_until", during(hour(0), hour(8)), withdrawn(hour(0), hour(8), hour(8))),
		intersected("revoked_after_until", during(hour(0), hour(8)), withdrawn(hour(0), hour(8), hour(9))),
		intersected("cut_by_other_source", during(hour(2), hour(3)),
			withdrawn(hour(0), hour(8), hour(3)), during(hour(2), hour(9))),
		intersected("earliest_revocation", during(hour(4), hour(5)),
			withdrawn(hour(0), hour(8), hour(6)), withdrawn(hour(4), hour(9), hour(5))),
		disjoint("revoked_at_from", withdrawn(hour(0), hour(8), hour(0))),
		disjoint("revoked_before_from", withdrawn(hour(2), hour(8), hour(1))),
		disjoint("revoked_at_zero", withdrawn(hour(0), hour(8), time.Time{})),
	})
}

// 时区只是表示不同：同一个瞬时无论用 UTC 还是别的偏移书写，求交和相接的结论都一样。
func TestBoundsZones(t *testing.T) {
	// 同一段授权用 UTC 写起点、用 UTC+8 写截止，即 09:00Z 到 10:00Z。
	grant := during(moment(t, "2026-12-18T09:00:00Z"), moment(t, "2026-12-18T18:00:00+08:00"))
	// 身份来源用 UTC+8 写起点、用 UTC 写截止，即 08:30Z 到 11:00Z。
	identity := during(moment(t, "2026-12-18T16:30:00+08:00"), moment(t, "2026-12-18T11:00:00Z"))
	runCases(t, []boundsCase{
		intersected("mixed_representations",
			during(moment(t, "2026-12-18T09:00:00Z"), moment(t, "2026-12-18T10:00:00Z")), grant, identity),
		// 一段的截止 10:00+08:00 与另一段的起点 02:00Z 是同一个瞬时，首尾相接。
		disjoint("touching_across_zones",
			during(moment(t, "2026-12-18T00:00:00Z"), moment(t, "2026-12-18T10:00:00+08:00")),
			during(moment(t, "2026-12-18T02:00:00Z"), moment(t, "2026-12-18T20:00:00Z"))),
	})
}

// 来自真实时钟的时刻带单调读数，结果只保留 UTC 的墙上时刻。
func TestBoundsStripsClock(t *testing.T) {
	// 任意瞬时都适用，断言不依赖当前时间的具体取值。
	now := time.Now()
	got, ok := Bounds([]Span{during(now, now.Add(time.Hour))})
	// 结果须与去掉单调读数的 UTC 时刻逐字段相同。
	if !ok || got.From != now.UTC() || got.Until != now.Add(time.Hour).UTC() {
		t.Errorf("期望 %s 到 %s，实际 %s 到 %s（存在 %t）",
			now.UTC(), now.Add(time.Hour).UTC(), got.From, got.Until, ok)
	}
}

// 求交不修改传入的切片和指针：顺序、时刻字段和撤回时刻指向的值都原样保留。
func TestBoundsKeepsInput(t *testing.T) {
	// 乱序且带撤回时刻指针的四个来源。
	parts := []Span{
		withdrawn(hour(1), hour(7), hour(6)),
		during(hour(2), hour(6)),
		withdrawn(hour(0), hour(8), hour(5)),
		during(hour(2), hour(9)),
	}
	// 判定前留下深拷贝，供事后比对。
	before := snapshot(parts)
	got, ok := Bounds(parts)
	// 结果是收紧后的交集，入参逐项不变。
	if !ok || !matches(got, during(hour(2), hour(5)), true) || !same(parts, before) {
		t.Errorf("期望 02:00 到 05:00，实际 %+v（存在 %t），入参原样 %t", got, ok, same(parts, before))
	}
}

// activeCase 是一次命中判定，沿用共用的入参和期望并附带判定时刻。
type activeCase struct {
	verdict           // 共用的入参和期望。
	at      time.Time // 判定用的时刻。
}

// run 调用 Active 并核对结果。
func (c activeCase) run(t *testing.T) {
	t.Helper()
	// 判定前留下深拷贝，供事后比对。
	before := snapshot(c.parts)
	got, ok := Active(c.at, c.parts)
	c.verify(t, got, ok, before)
}

// hit 以用例名、判定时刻、期望交集和各时段构造一条期望命中的用例。
func hit(name string, at time.Time, want Span, parts ...Span) activeCase {
	return activeCase{verdict: verdict{label: name, parts: parts, want: want, ok: true}, at: at}
}

// miss 以用例名、判定时刻和各时段构造一条期望不命中的用例。
func miss(name string, at time.Time, parts ...Span) activeCase {
	return activeCase{verdict: verdict{label: name, parts: parts}, at: at}
}

// 时限边界：左闭右开，起点当刻命中，终点当刻已经不命中，前后一纳秒同样分明。
func TestActiveBoundaries(t *testing.T) {
	grant := during(hour(0), hour(8))
	runCases(t, []activeCase{
		hit("at_from", hour(0), grant, grant),
		hit("just_before_until", hour(8).Add(-time.Nanosecond), grant, grant),
		miss("at_until", hour(8), grant),
		miss("just_after_until", hour(8).Add(time.Nanosecond), grant),
		miss("just_before_from", hour(0).Add(-time.Nanosecond), grant),
		hit("inside", hour(4), grant, grant),
	})
}

// 多来源按交集判定：交集内命中并返回交集，落在某一段之外或交集之外都不命中。
func TestActiveIntersection(t *testing.T) {
	window := during(hour(2), hour(6))
	sources := []Span{during(hour(0), hour(8)), during(hour(2), hour(9)), during(hour(1), hour(6))}
	runCases(t, []activeCase{
		hit("at_intersection_from", hour(2), window, sources...),
		hit("just_before_intersection_until", hour(6).Add(-time.Nanosecond), window, sources...),
		miss("before_intersection", hour(1), sources...),
		miss("after_intersection", hour(6), sources...),
		miss("no_input", hour(3)),
		miss("disjoint_sources", hour(3), during(hour(0), hour(2)), during(hour(3), hour(5))),
		miss("zero_moment", time.Time{}, during(time.Time{}.Add(-time.Hour), time.Time{}.Add(time.Hour))),
	})
}

// 撤回时刻是实际截止：撤回当刻已经不命中，前一纳秒仍命中并返回截短后的交集。
func TestActiveRevocation(t *testing.T) {
	parts := []Span{withdrawn(hour(0), hour(8), hour(3))}
	runCases(t, []activeCase{
		hit("before_revocation", hour(3).Add(-time.Nanosecond), during(hour(0), hour(3)), parts...),
		miss("at_revocation", hour(3), parts...),
		miss("withdrawn_reservation", hour(4), withdrawn(hour(2), hour(8), hour(1))),
	})
}

// 判定时刻用别的时区书写时，只要与交集内的瞬时相同就同样命中，到截止瞬时同样不命中。
func TestActiveZones(t *testing.T) {
	window := during(moment(t, "2026-12-18T09:00:00Z"), moment(t, "2026-12-18T10:00:00Z"))
	runCases(t, []activeCase{
		hit("same_instant_other_zone", moment(t, "2026-12-18T17:30:00+08:00"), window, window),
		miss("other_zone_at_until", moment(t, "2026-12-18T18:00:00+08:00"), window),
	})
}
