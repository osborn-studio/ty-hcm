// Package bookrule 判定账套映射是否有效，以及同一组织上的主核算是否互相冲突。
// 本包只做纯计算，不接数据库；映射是否已启用、是否获准由调用方先行保证。
package bookrule

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"
)

// purposePrimary 是主核算用途，同一组织在同一业务的同一时刻只能有一份。
const purposePrimary = "PRIMARY"

// purposeSummary 是汇总用途，只引用已核结果，允许与其他映射重叠。
const purposeSummary = "SUMMARY"

// ErrInvalid 表示至少有一条账套映射不合规。
var ErrInvalid = errors.New("账套映射不合法")

// ErrOverlap 表示同一租户、业务和组织的有效期上存在多份主核算。
var ErrOverlap = errors.New("同一组织的有效期上存在多份主核算")

// Mapping 是一本账套在若干实际核算组织上的一条映射，由上游展开组织后传入。
type Mapping struct {
	TenantID int64     // 企业。
	BookID   int64     // 账套。
	Units    []int64   // 上游已展开的实际核算组织稳定编号，允许重复。
	Purpose  string    // 用途，只允许主核算 PRIMARY 或汇总 SUMMARY。
	Business string    // 适用业务，非全空白，只做精确比较。
	From     time.Time // 生效起点，含起点。
	Until    time.Time // 生效终点，不含终点，零值表示永久。
}

// Check 先校验全部映射，任一无效返回 ErrInvalid；全部有效后再查主核算冲突，任何冲突返回 ErrOverlap。
// 同租户、同业务、同组织的任意两份主核算有效期相交即为冲突，账套相同也不例外，汇总映射不参与。
// 本函数不修改入参，冲突检查按聚合键排序后单趟扫描，复杂度 O(n log n)。
func Check(mappings []Mapping) error {
	// 先校验全部映射，存在无效映射时不进入冲突检查。
	if !allValid(mappings) {
		return ErrInvalid
	}
	// 全部有效后，同租户、同业务、同组织的主核算有效期不得相交。
	if overlapping(primaryRows(mappings)) {
		return ErrOverlap
	}
	return nil
}

// allValid 判定全部映射均有效。
func allValid(mappings []Mapping) bool {
	// 逐条校验，遇到第一条无效映射即可下结论。
	for _, m := range mappings {
		// 任一映射不合规则整组无效。
		if !m.valid() {
			return false
		}
	}
	return true
}

// valid 判定一条映射本身是否有效。
func (m Mapping) valid() bool {
	// 编号、用途业务和有效期三方面须同时成立。
	return m.validNumbers() && m.validPurpose() && m.validPeriod()
}

// validNumbers 判定租户、账套和每个组织编号均为正，且至少给出一个组织。
func (m Mapping) validNumbers() bool {
	// 租户、账套编号须为正，组织列表不能为空。
	if m.TenantID <= 0 || m.BookID <= 0 || len(m.Units) == 0 {
		return false
	}
	// 上游已展开的实际核算组织逐个须为正。
	for _, unit := range m.Units {
		// 任一组织编号不为正即无效。
		if unit <= 0 {
			return false
		}
	}
	return true
}

// validPurpose 判定用途只为主核算或汇总，且业务非空、非全空白。
func (m Mapping) validPurpose() bool {
	// 用途只接受两种取值的精确写法。
	if m.Purpose != purposePrimary && m.Purpose != purposeSummary {
		return false
	}
	// 业务只要求非全空白，取值本身保留原样用于精确比较。
	return strings.TrimSpace(m.Business) != ""
}

// validPeriod 判定有效期成立：起点必填，终点为零表示永久，否则严格晚于起点。
func (m Mapping) validPeriod() bool {
	// 起点缺失的映射无法确定生效时刻。
	if m.From.IsZero() {
		return false
	}
	// 零终点表示永久；否则左闭右开区间须非空。
	return m.Until.IsZero() || m.Until.After(m.From)
}

// groupKey 是冲突判定的聚合键，只有租户、业务和组织都相同的映射才互相比较。
type groupKey struct {
	tenantID int64  // 企业。
	business string // 适用业务，精确比较。
	unit     int64  // 实际核算组织稳定编号。
}

// row 是一条主核算映射落在一个核算组织上的有效期。
type row struct {
	key   groupKey  // 所属聚合键。
	from  time.Time // 生效起点，含起点。
	until time.Time // 生效终点，不含终点，零值表示永久。
}

// primaryRows 把主核算映射展开为每个去重后的组织一行有效期，汇总映射允许重叠，不产生行。
func primaryRows(mappings []Mapping) []row {
	// 行数不少于映射条数，先按映射条数预留容量。
	rows := make([]row, 0, len(mappings))
	// 逐条映射筛选主核算并按组织展开。
	for _, m := range mappings {
		// 汇总只引用已核结果，允许重叠，不参与冲突检查。
		if m.Purpose != purposePrimary {
			continue
		}
		// 同一映射内重复的组织只保留一行，避免自己与自己相交。
		for _, unit := range uniqueUnits(m.Units) {
			rows = append(rows, m.rowOf(unit))
		}
	}
	return rows
}

// rowOf 返回本映射落在指定组织上的一行有效期。
func (m Mapping) rowOf(unit int64) row {
	return row{key: groupKey{tenantID: m.TenantID, business: m.Business, unit: unit}, from: m.From, until: m.Until}
}

// uniqueUnits 返回排序去重后的组织编号副本，不修改入参切片。
func uniqueUnits(units []int64) []int64 {
	// Sorted 先复制再排序，Compact 只作用于这份副本。
	return slices.Compact(slices.Sorted(slices.Values(units)))
}

// compare 按租户、业务、组织的先后比较两个聚合键。
func (k groupKey) compare(other groupKey) int {
	return cmp.Or(
		cmp.Compare(k.tenantID, other.tenantID),
		strings.Compare(k.business, other.business),
		cmp.Compare(k.unit, other.unit),
	)
}

// compareRows 先按聚合键再按起点、终点排序，使同键的行连续排列且起点单调不减。
func compareRows(a, b row) int {
	// 键不同的行按租户、业务、组织的先后排列。
	if byKey := a.key.compare(b.key); byKey != 0 {
		return byKey
	}
	// 同键的行按起点升序，起点相同再按终点。
	return cmp.Or(a.from.Compare(b.from), a.until.Compare(b.until))
}

// reach 是同一聚合键内已扫描各行覆盖到的最远终点。
type reach struct {
	key     groupKey  // 所属聚合键，换键后重新起算。
	until   time.Time // 有限终点中最晚的一个。
	forever bool      // 任一行为永久时为真。
}

// reachOf 以单独一行的终点作为其所属键的最远终点。
func reachOf(r row) reach {
	return reach{key: r.key, until: r.until, forever: r.until.IsZero()}
}

// covers 判定后续行是否与本键已有覆盖相交，不同键之间不相交。
func (r reach) covers(later row) bool {
	// 不同租户、业务或组织之间不比较。
	if r.key != later.key {
		return false
	}
	// 永久覆盖与此后任何起点都相交，否则起点早于最远终点即相交。
	return r.forever || later.from.Before(r.until)
}

// absorb 返回纳入后续一行之后的最远终点，换键时以该行重新起算。
func (r reach) absorb(later row) reach {
	// 换键后此前的终点不再相关。
	if r.key != later.key {
		return reachOf(later)
	}
	// 永久行之后最远终点也是永久。
	if later.until.IsZero() {
		r.forever = true
		return r
	}
	// 有限的行只在终点更晚时延长。
	if later.until.After(r.until) {
		r.until = later.until
	}
	return r
}

// overlapping 判定主核算行中是否存在同一聚合键内的有效期交集。
func overlapping(rows []row) bool {
	// 不足两行时不可能相交。
	if len(rows) < 2 {
		return false
	}
	// 就地排序新建的行切片，同键的行连续排列且起点单调不减。
	slices.SortFunc(rows, compareRows)
	// 首行的终点作为基准，从第二行起逐行推进。
	farthest := reachOf(rows[0])
	for _, cur := range rows[1:] {
		// 同键内起点落在已有覆盖之内即为交集。
		if farthest.covers(cur) {
			return true
		}
		// 纳入本行延长最远终点，换键时从新键重新起算。
		farthest = farthest.absorb(cur)
	}
	return false
}
