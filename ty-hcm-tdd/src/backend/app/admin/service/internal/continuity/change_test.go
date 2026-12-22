// 管理员资格变更的纯逻辑测试。
package continuity

import (
	"slices"
	"testing"
	"time"
)

// changeCase 是一次资格变更前后的快照及期望结论。
type changeCase struct {
	scope         Scope     // 判定所依据的管理范围。
	at            time.Time // 判定时刻。
	before, after []Window  // 变更前、变更后的管理人窗口快照。
	want          bool      // 期望的变更结论。
}

// snapshot 是判定前保存的两份窗口快照副本。
type snapshot struct {
	before, after []Window // 判定前的变更前、变更后窗口副本。
}

// snapshotOf 复制两份窗口快照，供判定之后比对。
func snapshotOf(before, after []Window) snapshot {
	return snapshot{before: slices.Clone(before), after: slices.Clone(after)}
}

// requireIntact 核对判定没有改动输入快照。
func (s snapshot) requireIntact(t *testing.T, before, after []Window) {
	t.Helper()
	// 纯函数不得排序或合并输入，并发后重新取快照再算依赖这一点。
	if !slices.Equal(before, s.before) || !slices.Equal(after, s.after) {
		t.Errorf("判定修改了输入：变更前 %+v，变更后 %+v", before, after)
	}
}

// run 调用公开判定函数，不观察内部实现。
func (c changeCase) run(t *testing.T) {
	t.Helper()
	// 先保存两份快照，判定之后再逐项比对。
	saved := snapshotOf(c.before, c.after)
	// 结论必须与期望一致。
	if got := CanChange(c.scope, c.at, c.before, c.after); got != c.want {
		t.Errorf("期望 %v，实际 %v，变更前 %+v，变更后 %+v", c.want, got, c.before, c.after)
	}
	// 判定不得改动输入快照。
	saved.requireIntact(t, c.before, c.after)
}

// change 构造在默认范围和默认时刻判定的用例。
func change(before, after []Window, want bool) changeCase {
	return changeCase{scope: admin, at: at, before: before, after: after, want: want}
}

// joined 在窗口末尾追加接替者，不改动原切片。
func joined(windows []Window, successor ...Window) []Window {
	return append(slices.Clone(windows), successor...)
}

// rejectEitherSide 核实窗口无论出现在变更前还是变更后，都不能支撑变更。
func rejectEitherSide(t *testing.T, windows []Window) {
	t.Helper()
	// 出现在变更后等于移走最后的管理人，出现在变更前等于变更前已失管。
	for _, w := range windows {
		change(sole, []Window{w}, false).run(t)
		change([]Window{w}, sole, false).run(t)
	}
}

// C23 范围内最后一名管理员不能被移走，变更前后失管都拒绝。
func TestChangeLastAdmin(t *testing.T) {
	// 变更前后一致不影响当前唯一的管理人。
	change(sole, sole, true).run(t)
	// 移走他之后变更后失管，拒绝。
	change(sole, nil, false).run(t)
	// 变更前已无人管理只能走受控恢复，不能借本次变更补位。
	change(nil, sole, false).run(t)
	// 仅未来候选不算当前有人管理，两侧都一样。
	later := []Window{forever(8, at.Add(time.Second))}
	change(later, sole, false).run(t)
	change(sole, later, false).run(t)
}

// C23 接替者必须在原管理员失效的同一时刻已经生效，晚一秒都会留下空档。
func TestChangeHandover(t *testing.T) {
	// end 是预约撤销原管理员的时刻。
	end := at.Add(hour)
	// shortened 只缩短原管理员，没有安排接替者。
	shortened := []Window{bounded(7, at, end)}
	// 临界点相接可以承接。
	change([]Window{forever(7, at)}, joined(shortened, forever(8, end)), true).run(t)
	// 接替晚一秒产生新空档。
	change([]Window{forever(7, at)}, joined(shortened, forever(8, end.Add(time.Second))), false).run(t)
	// 只缩短原管理员而没有接替同样拒绝。
	change([]Window{forever(7, at)}, shortened, false).run(t)
	// 原管理员提前一秒结束而接替者没有提前，同样有空档。
	change([]Window{forever(7, at)}, []Window{bounded(7, at, end.Add(-time.Second)), forever(8, end)}, false).run(t)
}

// C23 接替者提前生效形成重叠时可以承接，前提是覆盖终点与原覆盖一致。
func TestChangeHandoverOverlap(t *testing.T) {
	// end 是预约撤销原管理员的时刻，t3 是原覆盖的终点。
	end, t3 := at.Add(hour), at.Add(3*hour)
	// shortened 只缩短原管理员，接替者由各用例追加。
	shortened := []Window{bounded(7, at, end)}
	// 原覆盖无期限，接替者提前一秒生效且同样无期限，终点一致。
	change([]Window{forever(7, at)}, joined(shortened, forever(8, end.Add(-time.Second))), true).run(t)
	// 原覆盖到 12:00 为止，接替者提前一秒生效且同样到 12:00，终点一致。
	change([]Window{bounded(7, at, t3)}, joined(shortened, bounded(8, end.Add(-time.Second), t3)), true).run(t)
}

// C23 提前重叠但接替者终点早于原覆盖终点时，之后是本次新增的空档，单独保留为拒绝。
func TestChangeHandoverOverlapShortfall(t *testing.T) {
	// 原管理员在 10:00 被缩短，接替者 09:59:59 提前生效但仅到 11:00。
	end := at.Add(hour)
	after := joined([]Window{bounded(7, at, end)}, bounded(8, end.Add(-time.Second), end.Add(hour)))
	// 原覆盖无期限，11:00 之后失去覆盖，拒绝。
	change([]Window{forever(7, at)}, after, false).run(t)
}

// C23 自然到期不续权，既有的未来缺口不算本次变更新增。
func TestChangeExpiry(t *testing.T) {
	// expiring 是一名到 end 自然到期的管理员。
	end := at.Add(hour)
	expiring := []Window{bounded(7, at, end)}
	// 原样保留到期窗口不算损失，到期后无人管理只是既存风险。
	change(expiring, expiring, true).run(t)
	// 提前结束才算损失了原有覆盖。
	change(expiring, []Window{bounded(7, at, end.Add(-time.Second))}, false).run(t)
	// 增加接替者只会缩小缺口，接替晚一秒也不算新增损失。
	change(expiring, joined(expiring, forever(8, end)), true).run(t)
	change(expiring, joined(expiring, forever(8, end.Add(time.Second))), true).run(t)
	// 原时段由另一账号原样承接。
	change(expiring, []Window{bounded(8, at, end)}, true).run(t)
}

// C23 既存缺口之后更晚的覆盖也是原有覆盖，失去它同样拒绝；两段之间不能出现新空档。
func TestChangeExistingGap(t *testing.T) {
	// t1、t2 之间是既存空档，t3 是更晚一段的终点。
	t1, t2, t3 := at.Add(hour), at.Add(3*hour), at.Add(5*hour)
	// gapped 在 t1 到 t2 之间本来就无人管理。
	gapped := []Window{bounded(7, at, t1), bounded(8, t2, t3)}
	// 既存空档 [t1,t2) 不因本次变更被误判为新增。
	change(gapped, gapped, true).run(t)
	// 失去更晚的一段是本次新增的损失。
	change(gapped, []Window{bounded(7, at, t1)}, false).run(t)
	// 更晚的覆盖被截短同样是损失。
	change(gapped, []Window{bounded(7, at, t1), bounded(8, t2, t3.Add(-time.Second))}, false).run(t)
	// 提前接续缩小既存缺口，允许。
	change(gapped, []Window{bounded(7, at, t1), forever(8, t1)}, true).run(t)
	// continuous 由首尾相接的两段组成连续覆盖。
	continuous := []Window{bounded(7, at, t1), bounded(8, t1, t3)}
	// 两段之间被拉开一秒即为新空档。
	change(continuous, []Window{bounded(7, at, t1), bounded(8, t1.Add(time.Second), t3)}, false).run(t)
	// 只留前一段同样失去后一段的覆盖。
	change(continuous, []Window{bounded(7, at, t1)}, false).run(t)
}

// C23 同一账号重复分配只按合并后的时段计算，不按分配条数。
func TestChangeDuplicate(t *testing.T) {
	// t1、t2 是同一账号两段的分界时刻。
	t1, t2 := at.Add(hour), at.Add(2*hour)
	// twin 是同一账号的两条相同分配。
	twin := []Window{forever(7, at), forever(7, at)}
	// 移除一条重复分配后该账号仍然管理，重复添加不改覆盖。
	change(twin, twin[:1], true).run(t)
	change(twin[:1], twin, true).run(t)
	// pair 是两个不同账号，移走任一人仍有另一人。
	pair := []Window{forever(7, at), forever(8, at)}
	change(pair, twin[:1], true).run(t)
	change(pair, []Window{forever(8, at)}, true).run(t)
	// 同一账号的两段相接算连续，全部移除即失管。
	change([]Window{bounded(7, at, t1), forever(7, t1)}, nil, false).run(t)
	// 同一账号后段起点推后一秒是本次新增的损失。
	change([]Window{bounded(7, at, t1), forever(7, t2)}, []Window{bounded(7, at, t1), forever(7, t2.Add(time.Second))}, false).run(t)
}

// C23 两名管理员并发互撤：各自基于旧快照都能通过，提交前重新取快照才能发现最后一人。
func TestChangeConcurrentSnapshot(t *testing.T) {
	// both 是两个事务最初读到的两名管理员。
	both := []Window{forever(7, at), forever(8, at)}
	// 两个事务都读到两名管理员，各自只移走对方。
	change(both, []Window{forever(8, at)}, true).run(t)
	change(both, []Window{forever(7, at)}, true).run(t)
	// 先提交的事务已经移走一人，后者重新取快照后只剩最后一人，必须拒绝。
	change([]Window{forever(8, at)}, nil, false).run(t)
	// 旧快照未被判定改动，可供重新比对。
	if !slices.Equal(both, []Window{forever(7, at), forever(8, at)}) {
		t.Errorf("快照被修改：%+v", both)
	}
}

// C23 非法范围、零时刻以及范围外的窗口都不能支撑变更。
func TestChangeInvalid(t *testing.T) {
	// 非法范围一律拒绝，即使变更前后完全一致。
	for _, s := range illegal {
		changeCase{scope: s, at: at, before: sole, after: sole, want: false}.run(t)
	}
	// 零时刻无法判定当前是否有人管理。
	changeCase{scope: admin, at: time.Time{}, before: sole, after: sole, want: false}.run(t)
	// 跨企业或不同范围的窗口出现在任一侧都不能补足。
	rejectEitherSide(t, outside)
	// 零账号、空时段、倒置时段、仅未来候选的窗口出现在任一侧同样不能补足。
	rejectEitherSide(t, useless)
}
