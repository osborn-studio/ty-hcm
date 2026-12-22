// 管理员资格变更与预约交接的判定入口，只做纯计算。
package continuity

import "time"

// Handover 是一次明确的预约交接：交出者 From 在 At 把管理权交给接替者 To。
type Handover struct {
	Now  time.Time // 判定所依据的当前时刻。
	At   time.Time // 交接时刻；等于当前时刻表示即时交接，不得早于当前时刻。
	From uint32    // 交出者账号。
	To   uint32    // 接替者账号。
}

// feasible 核实交接计划的时刻与账号有效、双方不是同一人，且交接时刻不在过去。
func (h Handover) feasible() bool {
	// 时刻缺失、账号为零、交出者与接替者相同，或交接时刻早于当前，均不成立。
	return !h.Now.IsZero() && !h.At.IsZero() && h.From != 0 && h.To != 0 && h.From != h.To && !h.At.Before(h.Now)
}

// CheckHandover 判定一次明确的预约交接能否提交，纯函数，不修改输入。
// 除一般变更不得减少原有覆盖外，交出者须在变更前从当前一直管理到交接时刻（即时交接须此刻有效），
// 接替者须在变更后于交接当刻同企业同范围生效，且变更后从当前到交接时刻（含当刻）没有缺口。
// 交接之后交出者可以保留其他权利，本函数不强求其全部失权。
func CheckHandover(scope Scope, plan Handover, before, after []Window) bool {
	// 计划不成立，或一般变更判断不通过（范围非法、当前失管、原有覆盖减少）时拒绝。
	if !plan.feasible() || !CanChange(scope, plan.Now, before, after) {
		return false
	}
	// 交出者须在变更前覆盖当前到交接时刻。
	if !yieldsFrom(scope, plan, before) {
		return false
	}
	// 接替者须在变更后于交接当刻生效。
	if !holdsAt(scope, plan.At, after, plan.To) {
		return false
	}
	// 变更后从当前到交接时刻（含当刻）不得出现缺口。
	gap, open := FirstGap(scope, plan.Now, after)
	return !open || gap.After(plan.At)
}

// yieldsFrom 核实交出者在变更前从当前起一直管理到交接时刻，即时交接时须此刻有效。
func yieldsFrom(s Scope, plan Handover, before []Window) bool {
	// 只看交出者本人的覆盖段。
	from := merge(collect(s, plan.Now, windowsOf(before, plan.From)))
	// 此刻必须已生效，且直到交接时刻没有缺口。
	return coversAt(from, plan.Now) && reachesUntil(from, plan.Now, plan.At)
}

// CanChange 判定一次管理员资格变更能否提交，纯函数，不修改输入，
// 并发后重新取快照再算即可在提交时复验最后一名管理员保护。
// 变更前后在 at 时刻都必须有人管理，且 after 不能失去 before 原本覆盖的任何未来时段；
// before 已有的未来缺口不算本次新增，自然到期也不续权。
func CanChange(scope Scope, at time.Time, before, after []Window) bool {
	// 非法范围或缺失时刻无法判定，一律拒绝。
	if !valid(scope) || at.IsZero() {
		return false
	}
	// 变更前后在查询时刻都必须有人管理。
	previous, current := merge(collect(scope, at, before)), merge(collect(scope, at, after))
	// 变更前失管只能走受控恢复，变更后失管是移走了最后的管理人，均拒绝。
	if !coversAt(previous, at) || !coversAt(current, at) {
		return false
	}
	// 变更后不得失去变更前已经覆盖的任何时段。
	return contains(current, previous)
}

// coversAt 核实合并后的第一段从查询时刻开始，即当前有人管理。
func coversAt(parts []span, at time.Time) bool {
	// 仅未来生效的候选不算当前有人管理。
	return len(parts) > 0 && !parts[0].start.After(at)
}

// holdsAt 核实指定账号的窗口在 at 当刻为范围提供有效覆盖。
func holdsAt(s Scope, at time.Time, windows []Window, user uint32) bool {
	// 只看本人已经生效且尚未结束的覆盖段。
	return coversAt(merge(collect(s, at, windowsOf(windows, user))), at)
}

// reachesUntil 核实覆盖从 start 起一直延续到 until（不含），空区间视为满足。
func reachesUntil(parts []span, start, until time.Time) bool {
	// 交接与当前同一时刻时没有区间需要覆盖。
	if !start.Before(until) {
		return true
	}
	// 整段 [start, until) 必须落在覆盖之内。
	return contains(parts, []span{{start: start, end: until}})
}

// contains 核实 inner 的每一段都被 outer 完整覆盖，两列均已排序合并。
func contains(outer, inner []span) bool {
	// outer 的下标只向后移动，两列均已排序且段间留有空隙。
	next := 0
	// 逐段核对 inner 的覆盖没有丢失。
	for _, want := range inner {
		// 跳过在目标段开始前就已经结束的覆盖，相接的前一段不覆盖目标段起点。
		for next < len(outer) && outer[next].excludes(want.start) {
			next++
		}
		// 没有从目标段起点延续的覆盖，说明该时刻已失去管理。
		if next == len(outer) || outer[next].start.After(want.start) {
			return false
		}
		// 覆盖必须延续到目标段终点，无期限的覆盖可以承接任何目标段。
		if !outer[next].unbounded && (want.unbounded || outer[next].end.Before(want.end)) {
			return false
		}
	}
	return true
}
