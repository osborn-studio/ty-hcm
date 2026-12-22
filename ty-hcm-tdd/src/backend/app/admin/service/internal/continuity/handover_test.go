// 预约交接判定的纯逻辑测试。
package continuity

import (
	"testing"
	"time"
)

// handoverCase 是一次预约交接判定的用例。
type handoverCase struct {
	scope  Scope    // 判定所依据的管理范围。
	plan   Handover // 交接计划，From 为交出者，To 为接替者。
	before []Window // 变更前的管理人窗口快照。
	after  []Window // 变更后的管理人窗口快照。
	want   bool     // 期望的交接结论。
}

// run 调用公开判定函数，不观察内部实现，同时核对两份快照原样保留。
func (c handoverCase) run(t *testing.T) {
	t.Helper()
	// 先保存两份快照，判定之后再逐项比对。
	saved := snapshotOf(c.before, c.after)
	// 结论必须与期望一致。
	if got := CheckHandover(c.scope, c.plan, c.before, c.after); got != c.want {
		t.Errorf("期望 %v，实际 %v，计划 %+v，变更前 %+v，变更后 %+v", c.want, got, c.plan, c.before, c.after)
	}
	// 判定不得改动输入快照。
	saved.requireIntact(t, c.before, c.after)
}

// check 构造在默认范围下的交接用例，账号 7 为交出者、账号 8 为接替者。
func check(plan Handover, before, after []Window, want bool) handoverCase {
	return handoverCase{scope: admin, plan: plan, before: before, after: after, want: want}
}

// handoverTo 构造账号 7 在 target 时刻交给账号 8 的交接计划；target 等于 at 即即时交接。
func handoverTo(target time.Time) Handover {
	return Handover{Now: at, At: target, From: 7, To: 8}
}

// C23 同步接替成功：即时交接，或接替者恰在交接时刻生效；原人可以保留其他权利。
func TestHandoverSync(t *testing.T) {
	// T 是预约的交接时刻。
	T := at.Add(hour)
	// 即时交接：交出者此刻有效，接替者此刻在变更后生效。
	check(handoverTo(at), []Window{forever(7, at)}, []Window{forever(8, at)}, true).run(t)
	// 即时交接且交出者保留权利，不强求原人失权。
	check(handoverTo(at), []Window{forever(7, at)}, []Window{forever(7, at), forever(8, at)}, true).run(t)
	// 预约到 T：交出者到 T 为止，接替者恰在 T 生效。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T)}, true).run(t)
	// 交出者自然到期 T，接替者恰在 T 生效。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(8, T)}, true).run(t)
	// 交出者保留无期限权利，接替者在 T 追加生效。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{forever(7, at), forever(8, T)}, true).run(t)
	// 接替者提前一秒生效形成重叠，在 T 当刻同样有效。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T.Add(-time.Second))}, true).run(t)
	// 接替者有期限：交接之后才出现的缺口不影响本次交接。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), bounded(8, T, T.Add(hour))}, true).run(t)
}

// C23 原人自然到期 T 而接替者 T+1 秒才生效：指定的接替者未在交接当刻生效，拒绝。
func TestHandoverLateSuccessor(t *testing.T) {
	// T 是原人自然到期及预约交接的时刻。
	T := at.Add(hour)
	// 原人自然到期 T，接替者晚一秒。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(8, T.Add(time.Second))}, false).run(t)
	// 原人仍有效但预约在 T 交接，接替者晚一秒。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T.Add(time.Second))}, false).run(t)
	// 接替者提前生效却在交接当刻之前已经到期，终点不含。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), bounded(8, at, T)}, false).run(t)
	// 接替者只晚一纳秒，同样未在交接当刻生效。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(8, T.Add(time.Nanosecond))}, false).run(t)
	// 对照：同一原人到期 T，接替者恰在 T 生效则允许。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(8, T)}, true).run(t)
}

// C23 有第三人填补使变更后没有缺口，但指定的接替者未在交接当刻生效，仍然拒绝。
func TestHandoverNomineeOnly(t *testing.T) {
	// T 是预约的交接时刻。
	T := at.Add(hour)
	// 第三人 9 从 T 起接管，指定接替者 8 一小时后才生效。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(9, T), forever(8, T.Add(hour))}, false).run(t)
	// 第三人从 T 起接管，指定接替者根本不在变更后。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(9, T)}, false).run(t)
	// 指定接替者在其他企业或其他范围生效，不算本范围的接替。
	nominee := []Window{
		{TenantID: 2, Scope: admin.Key, UserID: 8, Start: T},
		{TenantID: admin.TenantID, Scope: "role:hr", UserID: 8, Start: T},
	}
	for _, w := range nominee {
		check(handoverTo(T), []Window{bounded(7, at, T), forever(9, T)}, []Window{bounded(7, at, T), forever(9, T), w}, false).run(t)
	}
	// 对照：第三人填补且指定接替者在 T 当刻有效，允许。
	check(handoverTo(T), []Window{bounded(7, at, T)}, []Window{bounded(7, at, T), forever(9, T), forever(8, T)}, true).run(t)
}

// C23 从当前到交接时刻（含当刻）之间哪怕一瞬间的空档都拒绝。
func TestHandoverInstantGap(t *testing.T) {
	// T 是原人被缩短到的时刻，交接预约在其后一秒或一纳秒。
	T := at.Add(hour)
	// 原人仍有效，预约在一秒后交接；变更后原人到 T、接替者 T+1 秒，中间有一秒空档。
	check(handoverTo(T.Add(time.Second)), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T.Add(time.Second))}, false).run(t)
	// 一纳秒的空档同样拒绝。
	check(handoverTo(T.Add(time.Nanosecond)), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T.Add(time.Nanosecond))}, false).run(t)
	// 原人在变更后被提前截断一秒，即使接替者按预约生效也有空档。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T.Add(-time.Second)), forever(8, T)}, false).run(t)
	// 对照：同样的原人，接替者按交接时刻生效且没有空档则允许。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T)}, true).run(t)
}

// C23 交出者必须在变更前从当前一直管理到交接时刻；即时交接时须此刻有效。
func TestHandoverGiver(t *testing.T) {
	// T 是预约的交接时刻。
	T := at.Add(hour)
	// 第三人 9 始终在岗，使变更后没有缺口且原有覆盖未减少，只留下交出者这一项不满足。
	keeper := forever(9, at)
	// 交出者不在变更前。
	check(handoverTo(T), []Window{keeper}, []Window{keeper, forever(8, T)}, false).run(t)
	// 交出者在变更前到 T 到期，交接却预约在 T+1h。
	check(handoverTo(T.Add(hour)), []Window{bounded(7, at, T), keeper}, []Window{bounded(7, at, T), keeper, forever(8, T.Add(hour))}, false).run(t)
	// 交出者在变更前提前一纳秒到期，到交接时刻之前仍有一纳秒缺口。
	check(handoverTo(T), []Window{bounded(7, at, T.Add(-time.Nanosecond)), keeper}, []Window{bounded(7, at, T.Add(-time.Nanosecond)), keeper, forever(8, T)}, false).run(t)
	// 交出者在变更前中途有一秒空档。
	gapped := []Window{bounded(7, at, T), forever(7, T.Add(time.Second))}
	check(handoverTo(T.Add(hour)), joined(gapped, keeper), joined(gapped, keeper, forever(8, T.Add(hour))), false).run(t)
	// 交出者在其他企业或其他范围管理，不算本范围的交出者。
	giver := []Window{
		{TenantID: 2, Scope: admin.Key, UserID: 7, Start: at},
		{TenantID: admin.TenantID, Scope: "role:hr", UserID: 7, Start: at},
	}
	for _, w := range giver {
		check(handoverTo(T), []Window{keeper, w}, []Window{keeper, w, forever(8, T)}, false).run(t)
	}
	// 即时交接时交出者尚未生效，或此刻已经到期。
	check(handoverTo(at), []Window{keeper, forever(7, T)}, []Window{keeper, forever(7, T), forever(8, at)}, false).run(t)
	check(handoverTo(at), []Window{keeper, bounded(7, at.Add(-hour), at)}, []Window{keeper, bounded(7, at.Add(-hour), at), forever(8, at)}, false).run(t)
}

// C23 交接计划本身不成立时拒绝：交出者与接替者是同一人。
func TestHandoverSameAccount(t *testing.T) {
	// T 是预约的交接时刻。
	T := at.Add(hour)
	// 账号 7 自己交给自己：变更前后覆盖完全一致，若不核对同一人将被放行。
	same := Handover{Now: at, At: T, From: 7, To: 7}
	check(same, []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(7, T)}, false).run(t)
	// 对照：换成另一账号接替则允许。
	check(handoverTo(T), []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T)}, true).run(t)
}

// C23 交接计划本身不成立时拒绝：账号为零、时刻缺失或已过去、范围非法。
func TestHandoverPlan(t *testing.T) {
	// T 是预约的交接时刻；交出者、接替者都已就位，只留计划本身的问题。
	T := at.Add(hour)
	// 逐项破坏计划：账号为零、交接时刻缺失或早于当前一纳秒、当前时刻缺失。
	before, after := []Window{forever(7, at)}, []Window{bounded(7, at, T), forever(8, T)}
	broken := []Handover{
		{Now: at, At: T, From: 0, To: 8},
		{Now: at, At: T, From: 7, To: 0},
		{Now: at, At: at.Add(-time.Nanosecond), From: 7, To: 8},
		{Now: at, At: time.Time{}, From: 7, To: 8},
		{Now: time.Time{}, At: T, From: 7, To: 8},
	}
	for _, plan := range broken {
		handoverCase{scope: admin, plan: plan, before: before, after: after, want: false}.run(t)
	}
	// 范围非法一律拒绝。
	for _, s := range illegal {
		handoverCase{scope: s, plan: handoverTo(T), before: before, after: after, want: false}.run(t)
	}
}

// C23 交接时刻已过去时拒绝，即使交出者当前有效、接替者早已生效、变更后也没有缺口。
func TestHandoverPast(t *testing.T) {
	// 交出者当前有效，接替者从一小时前起就已生效，交接时刻无论落在哪一刻他都已生效。
	before, after := []Window{forever(7, at)}, []Window{bounded(7, at, at.Add(hour)), forever(8, at.Add(-hour))}
	// 交接时刻早于当前一纳秒，只留下"已过去"这一项不满足。
	check(Handover{Now: at, At: at.Add(-time.Nanosecond), From: 7, To: 8}, before, after, false).run(t)
	// 对照：同一组快照改为即时交接则允许。
	check(handoverTo(at), before, after, true).run(t)
}

// C23 预约交接同时仍须满足一般变更的原有覆盖判断，减少原有覆盖时拒绝。
func TestHandoverKeepsCoverage(t *testing.T) {
	// T 是预约的交接时刻；第三人 9 原本无期限在岗。
	T := at.Add(hour)
	// 交出者与接替者都满足交接条件，但第三人被移走而接替者只到 T+1h，此后的原有覆盖减少。
	check(handoverTo(T), []Window{bounded(7, at, T), forever(9, at)}, []Window{bounded(7, at, T), bounded(8, T, T.Add(hour))}, false).run(t)
	// 对照：第三人原样保留则允许。
	check(handoverTo(T), []Window{bounded(7, at, T), forever(9, at)}, []Window{bounded(7, at, T), forever(8, T), forever(9, at)}, true).run(t)
	// 变更前已无人管理时不能借交接补位。
	check(handoverTo(T), nil, []Window{bounded(8, at, T)}, false).run(t)
}
