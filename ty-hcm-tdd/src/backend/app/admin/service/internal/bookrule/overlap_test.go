// 账套映射有效性校验与主核算防重的纯逻辑测试。
package bookrule

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// base 是合成的生效起点，用例不依赖真实时钟。
var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// tenant 是用例共用的租户编号。
const tenant int64 = 7

// business 是用例共用的业务名称。
const business = "工资"

// month 返回 base 之后第 n 个月的首日，用例按月划分有效期。
func month(n int) time.Time {
	return base.AddDate(0, n, 0)
}

// changed 返回应用一处修改后的副本，用于构造单项不合规的映射。
func (m Mapping) changed(change func(*Mapping)) Mapping {
	change(&m)
	return m
}

// primary 构造一本账套在若干实际核算组织上的主核算映射，until 为零表示永久。
func primary(book int64, from, until time.Time, units ...int64) Mapping {
	return Mapping{
		TenantID: tenant, BookID: book, Units: units,
		Purpose: "PRIMARY", Business: business, From: from, Until: until,
	}
}

// summary 构造一本账套在若干实际核算组织上的汇总映射，until 为零表示永久。
func summary(book int64, from, until time.Time, units ...int64) Mapping {
	return Mapping{
		TenantID: tenant, BookID: book, Units: units,
		Purpose: "SUMMARY", Business: business, From: from, Until: until,
	}
}

// wantCase 是一次判定及其期望结果。
type wantCase struct {
	name     string    // 用例名。
	mappings []Mapping // 待判定的映射快照。
	want     error     // 期望返回的错误，nil 表示通过。
}

// spot 以用例名、期望错误和映射生成一条用例。
func spot(name string, want error, mappings ...Mapping) wantCase {
	return wantCase{name: name, mappings: mappings, want: want}
}

// invalidSpot 返回用例生成器，它把基准映射改掉一处，生成一条期望 ErrInvalid 的用例。
func invalidSpot(valid Mapping) func(string, func(*Mapping)) wantCase {
	return func(name string, change func(*Mapping)) wantCase {
		return spot(name, ErrInvalid, valid.changed(change))
	}
}

// run 调用公开判定函数，核对期望错误，并确认输入原样保留。
func (c wantCase) run(t *testing.T) {
	t.Helper()
	// 判定前留下含组织切片的深拷贝，供事后比对。
	before := snapshot(c.mappings)
	// 只通过公开入口判定。
	got := Check(c.mappings)
	// 错误须与期望一致，映射及其组织顺序不得被修改。
	if !errors.Is(got, c.want) || !same(c.mappings, before) {
		t.Errorf("期望 %v，实际 %v，输入原样 %t，映射 %+v", c.want, got, same(c.mappings, before), c.mappings)
	}
}

// runCases 把一组用例逐条作为子测试运行。
func runCases(t *testing.T, cases []wantCase) {
	t.Helper()
	// 每条用例独立成子测试，失败时可以直接定位。
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

// snapshot 深拷贝一组映射，组织切片另行复制，避免与原映射共享底层数组。
func snapshot(mappings []Mapping) []Mapping {
	copied := slices.Clone(mappings)
	// 逐条复制组织切片。
	for i := range copied {
		copied[i].Units = slices.Clone(copied[i].Units)
	}
	return copied
}

// same 逐项比对两组映射，含组织顺序，用于确认判定没有修改输入。
func same(got, want []Mapping) bool {
	return slices.EqualFunc(got, want, func(a, b Mapping) bool {
		return a.TenantID == b.TenantID && a.BookID == b.BookID && a.Purpose == b.Purpose &&
			a.Business == b.Business && a.From.Equal(b.From) && a.Until.Equal(b.Until) &&
			slices.Equal(a.Units, b.Units)
	})
}

// badNumbers 列出租户、账套或组织编号不合规的映射，每条只在有效映射的基础上偏离一处。
func badNumbers(valid Mapping) []wantCase {
	// invalid 把基准映射改掉一处。
	invalid := invalidSpot(valid)
	return []wantCase{
		invalid("zero_tenant", func(m *Mapping) { m.TenantID = 0 }),
		invalid("negative_tenant", func(m *Mapping) { m.TenantID = -1 }),
		invalid("zero_book", func(m *Mapping) { m.BookID = 0 }),
		invalid("negative_book", func(m *Mapping) { m.BookID = -2 }),
		invalid("no_units", func(m *Mapping) { m.Units = nil }),
		invalid("empty_units", func(m *Mapping) { m.Units = []int64{} }),
		invalid("zero_unit", func(m *Mapping) { m.Units = []int64{10, 0} }),
		invalid("negative_unit", func(m *Mapping) { m.Units = []int64{-3, 10} }),
	}
}

// badPurpose 列出用途或业务不合规的映射，每条只在有效映射的基础上偏离一处。
func badPurpose(valid Mapping) []wantCase {
	// invalid 把基准映射改掉一处。
	invalid := invalidSpot(valid)
	return []wantCase{
		invalid("missing_business", func(m *Mapping) { m.Business = "" }),
		invalid("blank_business", func(m *Mapping) { m.Business = " \t\r\n\u3000" }),
		invalid("missing_purpose", func(m *Mapping) { m.Purpose = "" }),
		invalid("lowercase_purpose", func(m *Mapping) { m.Purpose = "primary" }),
		invalid("padded_purpose", func(m *Mapping) { m.Purpose = "PRIMARY " }),
		invalid("unknown_purpose", func(m *Mapping) { m.Purpose = "DETAIL" }),
	}
}

// badPeriod 列出有效期不合规的映射，每条只在有效映射的基础上偏离一处。
func badPeriod(valid Mapping) []wantCase {
	// invalid 把基准映射改掉一处。
	invalid := invalidSpot(valid)
	return []wantCase{
		invalid("missing_from", func(m *Mapping) { m.From = time.Time{} }),
		invalid("missing_from_and_until", func(m *Mapping) { m.From, m.Until = time.Time{}, time.Time{} }),
		invalid("empty_period", func(m *Mapping) { m.Until = m.From }),
		invalid("inverted_period", func(m *Mapping) { m.Until = base.AddDate(0, -1, 0) }),
		invalid("inverted_by_nanosecond", func(m *Mapping) { m.Until = m.From.Add(-time.Nanosecond) }),
	}
}

// 任一映射单项不合规时整组返回 ErrInvalid。
func TestCheckRejectsInvalid(t *testing.T) {
	// 基准是一条有效期一个月的单组织主核算映射，各用例分别改掉其中一处。
	valid := primary(1, base, month(1), 10)
	// 编号、用途业务和有效期三类不合规用例合在一起逐条判定。
	runCases(t, slices.Concat(badNumbers(valid), badPurpose(valid), badPeriod(valid)))
}

// 无效映射无论是汇总映射、夹在有效映射之间还是出现在冲突之后，都返回 ErrInvalid。
func TestCheckInvalidEverywhere(t *testing.T) {
	runCases(t, []wantCase{
		spot("summary_without_units", ErrInvalid, summary(1, base, month(1))),
		spot("summary_inverted_period", ErrInvalid, summary(1, base, base.AddDate(0, -1, 0), 10)),
		spot("invalid_after_conflict", ErrInvalid,
			primary(1, base, month(2), 10), primary(2, month(1), month(3), 10), primary(0, base, time.Time{}, 10)),
		spot("invalid_between_valid", ErrInvalid,
			primary(9, base, time.Time{}, 10), primary(0, base, time.Time{}, 20), primary(8, base, time.Time{}, 30)),
	})
}

// 输入为空、单条映射、汇总重叠和重复组织都不构成无效或冲突。
func TestCheckAcceptsValid(t *testing.T) {
	runCases(t, []wantCase{
		spot("nil_input", nil),
		spot("empty_input", nil, []Mapping{}...),
		spot("bounded_primary", nil, primary(1, base, month(1), 10)),
		spot("forever_primary", nil, primary(1, base, time.Time{}, 10)),
		spot("padded_business", nil, primary(1, base, time.Time{}, 10).changed(func(m *Mapping) { m.Business = " 工资 " })),
		spot("duplicate_units", nil, primary(1, base, time.Time{}, 10, 10, 10)),
		spot("duplicate_units_across_mappings", nil, primary(1, base, time.Time{}, 10, 10, 11), primary(2, base, time.Time{}, 12, 12)),
		spot("summary_over_primary", nil, primary(1, base, time.Time{}, 10), summary(1, base, time.Time{}, 10)),
		spot("summary_over_summary", nil, summary(1, base, time.Time{}, 10), summary(2, base, time.Time{}, 10)),
	})
}

// 主核算左闭右开：首尾相接不算相交，乱序给入结果不变，同一账套分段生效也通过。
func TestCheckAdjacentPeriods(t *testing.T) {
	// 同一组织上按月相接的三段主核算，刻意倒序给入。
	reversed := []Mapping{
		primary(3, month(2), time.Time{}, 10),
		primary(2, month(1), month(2), 10),
		primary(1, base, month(1), 10),
	}
	// 相接与留有空隙两种分段，含一纳秒的边界。
	runCases(t, []wantCase{
		spot("adjacent_in_order", nil, reversed[2], reversed[1], reversed[0]),
		spot("adjacent_out_of_order", nil, reversed...),
		spot("gap_between_periods", nil, primary(1, base, month(1), 10), primary(2, month(3), month(4), 10)),
		spot("same_book_in_sequence", nil, primary(1, base, month(1), 10), primary(1, month(1), time.Time{}, 10)),
		spot("touching_by_nanosecond", nil, primary(1, base, base.Add(time.Nanosecond), 10), primary(2, base.Add(time.Nanosecond), month(1), 10)),
	})
}

// 跨租户、跨业务和不同组织的主核算互不比较，即使有效期完全相同也通过。
func TestCheckSeparateScopes(t *testing.T) {
	// 另一租户和另一业务上的永久主核算，其余字段与同组用例完全相同。
	otherTenant := primary(2, base, time.Time{}, 10).changed(func(m *Mapping) { m.TenantID = tenant + 1 })
	otherBusiness := primary(2, base, time.Time{}, 10).changed(func(m *Mapping) { m.Business = "社保" })
	// 逐条核对只有租户、业务或组织编号不同时不会判为冲突。
	runCases(t, []wantCase{
		spot("across_tenants", nil, primary(1, base, time.Time{}, 10), otherTenant),
		spot("across_businesses", nil, primary(1, base, time.Time{}, 10), otherBusiness),
		spot("distinct_units", nil, primary(1, base, time.Time{}, 10), primary(2, base, time.Time{}, 11)),
		spot("multi_unit_adjacent_on_shared_unit", nil, primary(1, base, month(2), 1, 2), primary(2, month(2), month(4), 2, 3)),
		spot("multi_unit_disjoint_units", nil, primary(1, base, time.Time{}, 1, 2, 3), primary(2, base, time.Time{}, 4, 5, 6)),
		// 组织乱序给入，判定不得为了去重而改动组织顺序。
		spot("multi_unit_unsorted_units", nil, primary(1, base, time.Time{}, 30, 10, 20), primary(2, base, time.Time{}, 60, 40, 50)),
	})
}

// 同租户、同业务、同组织的任意两份主核算有效期相交即返回 ErrOverlap，账套相同也不例外。
func TestCheckRejectsOverlap(t *testing.T) {
	runCases(t, []wantCase{
		spot("identical_same_book", ErrOverlap, primary(1, base, month(1), 10), primary(1, base, month(1), 10)),
		spot("partial_overlap", ErrOverlap, primary(1, base, month(2), 10), primary(2, month(1), month(3), 10)),
		spot("nested", ErrOverlap, primary(1, base, month(6), 10), primary(2, month(1), month(2), 10)),
		spot("same_start", ErrOverlap, primary(1, base, month(1), 10), primary(2, base, month(2), 10)),
		spot("same_end", ErrOverlap, primary(1, base, month(2), 10), primary(2, month(1), month(2), 10)),
		spot("forever_then_bounded", ErrOverlap, primary(1, base, time.Time{}, 10), primary(2, month(5), month(6), 10)),
		spot("bounded_then_forever", ErrOverlap, primary(1, base, month(6), 10), primary(2, month(5), time.Time{}, 10)),
		spot("two_forever", ErrOverlap, primary(1, base, time.Time{}, 10), primary(2, month(3), time.Time{}, 10)),
		spot("overlap_out_of_order", ErrOverlap, primary(2, month(1), month(3), 10), primary(1, base, month(2), 10)),
	})
}

// 交集只有一纳秒也算相交；链式相交、多组织只在其中一个组织上相交、中间夹着汇总映射同样判为冲突。
func TestCheckOverlapEdges(t *testing.T) {
	runCases(t, []wantCase{
		spot("overlap_by_nanosecond", ErrOverlap, primary(1, base, base.Add(2*time.Nanosecond), 10), primary(2, base.Add(time.Nanosecond), month(1), 10)),
		spot("chained_overlap", ErrOverlap, primary(1, base, month(5), 10), primary(2, month(1), month(2), 10), primary(3, month(2), month(3), 10)),
		spot("shared_unit_only", ErrOverlap, primary(1, base, month(3), 1, 2), primary(2, month(2), month(4), 2, 3)),
		spot("shared_unit_with_duplicates", ErrOverlap, primary(1, base, time.Time{}, 10, 10, 11), primary(2, base, time.Time{}, 11, 11, 12)),
		spot("summary_does_not_shield", ErrOverlap, primary(1, base, time.Time{}, 10), summary(1, base, time.Time{}, 10), primary(2, base, time.Time{}, 10)),
		// 组织乱序且带重复时，只在共有的组织 11 上相交。
		spot("shared_unit_among_unsorted_units", ErrOverlap, primary(1, base, time.Time{}, 12, 11, 10), primary(2, base, time.Time{}, 13, 11, 11)),
	})
}

// 分组很多时仍能发现其中唯一一对相交的主核算，大批量首尾相接的映射则通过。
func TestCheckManyGroups(t *testing.T) {
	// buried 在 3000 个组织相接的三段映射之后，追加一份与其中某个组织相交的永久主核算。
	buried := append(chained(3000), primary(9, base, time.Time{}, 1500))
	runCases(t, []wantCase{
		spot("chain_of_many_groups", nil, chained(3000)...),
		spot("conflict_buried_in_groups", ErrOverlap, buried...),
	})
}

// chained 返回 n 个组织上按月首尾相接的三段主核算，组织编号各不相同。
func chained(n int64) []Mapping {
	mappings := make([]Mapping, 0, 3*int(n))
	// 每个组织三段：首月、次月到第六月、此后永久。
	for unit := int64(1); unit <= n; unit++ {
		mappings = append(mappings,
			primary(1, base, month(1), unit),
			primary(2, month(1), month(6), unit),
			primary(3, month(6), time.Time{}, unit),
		)
	}
	return mappings
}

// 两个哨兵错误互不包容，调用方可以用 errors.Is 精确区分无效和冲突。
func TestCheckSentinels(t *testing.T) {
	// invalid 是缺组织的映射，conflict 是同一组织上的两份永久主核算。
	invalid := []Mapping{primary(0, base, time.Time{})}
	conflict := []Mapping{primary(1, base, time.Time{}, 10), primary(2, base, time.Time{}, 10)}
	// 无效只返回 ErrInvalid。
	if got := Check(invalid); got != ErrInvalid || errors.Is(got, ErrOverlap) {
		t.Errorf("期望 %v，实际 %v", ErrInvalid, got)
	}
	// 冲突只返回 ErrOverlap。
	if got := Check(conflict); got != ErrOverlap || errors.Is(got, ErrInvalid) {
		t.Errorf("期望 %v，实际 %v", ErrOverlap, got)
	}
}
