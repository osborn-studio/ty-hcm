// Package continuity 判定同一管理范围内管理员交接时段是否连续。
// 本包只做纯计算，不接数据库；窗口是否已启用、资格是否核实由调用方先行保证。
package continuity

import (
	"slices"
	"strings"
	"time"
)

// Scope 是一处完整的管理范围，由服务端核实后传入。
type Scope struct {
	TenantID uint32 // 企业。
	Key      string // 完整范围标识，只做精确比较。
}

// Window 是一名已启用且资格已核实的管理人覆盖的时段 [Start, End)。
type Window struct {
	TenantID uint32    // 企业。
	Scope    string    // 完整范围标识，须与 Scope.Key 完全一致。
	UserID   uint32    // 平台账号。
	Start    time.Time // 含起点，零值表示已经生效。
	End      time.Time // 不含终点，零值表示无期限。
}

// span 是裁剪到查询时刻之后的一段覆盖。
type span struct {
	start     time.Time // 含起点。
	end       time.Time // 不含终点，unbounded 时不参与比较。
	unbounded bool      // 是否没有终点。
}

// valid 核实企业为正且完整范围标识非空。
func valid(s Scope) bool {
	// 范围标识只允许精确比较，全空白等同于缺失。
	return s.TenantID > 0 && strings.TrimSpace(s.Key) != ""
}

// eligible 核实窗口身份有效且属于同一企业、同一完整范围。
func (w Window) eligible(s Scope) bool {
	// 零账号不是有效身份，跨企业和不同范围不能互相补足。
	if w.UserID == 0 || w.TenantID != s.TenantID || w.Scope != s.Key {
		return false
	}
	// 两端都给出时开始必须早于结束，空段和倒置段无效。
	return w.Start.IsZero() || w.End.IsZero() || w.Start.Before(w.End)
}

// clip 把窗口裁剪成从 at 起的覆盖段，已经结束的窗口不产生覆盖。
func (w Window) clip(at time.Time) (span, bool) {
	// 先按原样取出两端，零终点表示无期限。
	part := span{start: w.Start, end: w.End, unbounded: w.End.IsZero()}
	// 零起点表示已经生效，等价于从查询时刻开始。
	if part.start.IsZero() {
		part.start = at
	}
	// 终点不晚于查询时刻的窗口已经结束。
	if !part.unbounded && !part.end.After(at) {
		return span{}, false
	}
	// 已经开始的窗口从查询时刻起算，尚未开始的保留未来起点。
	if part.start.Before(at) {
		part.start = at
	}
	return part, true
}

// collect 复制范围内尚未结束的窗口，不修改输入切片。
func collect(s Scope, at time.Time, windows []Window) []span {
	// 结果只容纳裁剪后的副本。
	parts := make([]span, 0, len(windows))
	// 逐个窗口筛选并裁剪。
	for _, w := range windows {
		// 范围不符、身份无效或已经结束的窗口直接跳过。
		if !w.eligible(s) {
			continue
		}
		// 尚未结束的窗口以裁剪后的段计入。
		if part, ok := w.clip(at); ok {
			parts = append(parts, part)
		}
	}
	return parts
}

// windowsOf 复制出指定账号的窗口，供按账号核对覆盖，原切片不动。
func windowsOf(windows []Window, user uint32) []Window {
	// 结果只容纳账号相同的窗口。
	mine := make([]Window, 0, len(windows))
	// 逐个窗口按账号筛选。
	for _, w := range windows {
		// 其他账号的窗口不属于本人。
		if w.UserID == user {
			mine = append(mine, w)
		}
	}
	return mine
}

// merge 按起点排序后把相接或重叠的段并成互不相交的连续覆盖。
func merge(parts []span) []span {
	// 起点升序，便于一次扫描完成合并。
	slices.SortFunc(parts, func(a, b span) int { return a.start.Compare(b.start) })
	// 合并结果从空开始累积。
	merged := make([]span, 0, len(parts))
	// 逐段判断是延续上一段还是另起一段。
	for _, part := range parts {
		// 第一段或与上一段之间有空隙时另起一段。
		if last := len(merged) - 1; last < 0 || merged[last].endsBefore(part.start) {
			merged = append(merged, part)
			continue
		}
		// 首尾相接或重叠时延长上一段。
		merged[len(merged)-1].extend(part)
	}
	return merged
}

// endsBefore 核实本段在 target 之前已经结束且之间留有空隙；首尾相接不算空隙。
func (s span) endsBefore(target time.Time) bool {
	// 无期限的段永远不会结束。
	return !s.unbounded && s.end.Before(target)
}

// excludes 核实本段最迟到 target 为止，target 本身没有被覆盖。
func (s span) excludes(target time.Time) bool {
	// 无期限的段覆盖此后的一切时刻。
	return !s.unbounded && !s.end.After(target)
}

// extend 用起点不晚于本段终点的后一段延长本段。
func (s *span) extend(later span) {
	// 任一段无期限则合并后无期限。
	if later.unbounded {
		s.unbounded = true
		return
	}
	// 后一段终点更晚时才需要延长。
	if !s.unbounded && later.end.After(s.end) {
		s.end = later.end
	}
}
