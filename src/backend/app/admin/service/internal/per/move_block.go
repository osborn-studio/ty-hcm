// 独立终止只从执行受阻进入，未经核实的暂缓不能代替已登记的阻碍。
package per

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// transition 切开正常取消和异常处置，审批受阻没有可处置的执行证据。
func (m MoveCase) transition(f MoveFacts, a MoveAction) (MoveDecision, error) {
	k := m.Current
	if k.State == "READY" && k.BlockID == 0 {
		return m.ready(f, a)
	}
	if k.State != "BLOCKED" || k.BlockID < 1 || m.Pending != nil || !m.Block.applicable() {
		return MoveDecision{}, orgfacts.ErrConflict
	}
	return m.resolve(f, a)
}

// applicable 非锁期、非自然到期的阻碍继续由原业务处理。
func (b MoveBlock) applicable() bool {
	return b.Issue == "PER_PERIOD_LOCK" && len(b.Hits) > 0 || b.Issue == "PER_BASIS_INVALID" && b.NaturalLast != ""
}

// resolve 独立处置先复核签署人，再对照原阻碍。签署失效本身要落账。
func (m MoveCase) resolve(f MoveFacts, a MoveAction) (MoveDecision, error) {
	d := MoveDecision{State: "BLOCKED", Action: "VOID_TERMINATION", Block: m.Block}
	switch {
	case a.Action == "TERMINATE" && a.Decision > 0:
		d.VoidTermination = a.Decision
		if !m.independent(a) {
			return d, nil
		}
	// 核查可独立触发，不能自动终止。
	case a.Action == "INSPECT":
		if !m.permits(a.Actor, a.Action, []string{m.Person}) {
			return MoveDecision{}, orgfacts.ErrForbidden
		}
	default:
		return MoveDecision{}, orgfacts.ErrConflict
	}
	return m.revalidate(f, d)
}

// revalidate 锁期更正未明和重新具备执行资格走不同状态。
func (m MoveCase) revalidate(f MoveFacts, d MoveDecision) (MoveDecision, error) {
	now, err := m.obstacles(f)
	if err != nil {
		return MoveDecision{}, err
	}
	return m.recheck(d, now, f.Eligible), nil
}

// independent 排除全部历次经办、提出人、失权主体及员工本人，不能由配置权替代。
func (m MoveCase) independent(a MoveAction) bool {
	if len(m.Excluded) == 0 || a.Actor.Basis != a.Signed || strings.TrimSpace(a.Reason) == "" || strings.TrimSpace(a.Evidence) == "" {
		return false
	}
	excluded := slices.Concat(m.Excluded, []string{m.Person})
	return m.permits(a.Actor, "TERMINATE", excluded)
}

// recheck 事由重核与终止分两次登记。另有新阻碍时必须升版重记。
func (m MoveCase) recheck(d MoveDecision, b MoveBlock, eligible bool) MoveDecision {
	switch {
	case b.Pending:
		d.Action = "VERIFY"
	case b.Issue == "" && eligible:
		d.Action, d.State, d.Block = "RESTORE", "READY", MoveBlock{}
	case b.Issue == "":
		d.Action = "WAIT"
	case !m.Block.same(b):
		d.Action, d.Block = "BLOCK", b
	case d.VoidTermination == 0:
		d.Action = "WAIT"
	default:
		// 只退新增且未转实的预留。处置不能变更原岗位、工资或自然末日。
		d.Action, d.State, d.ReleaseRevision = "TERMINATE", "TERMINATED", m.Current.Revision
		d.VoidTermination = 0
	}
	return d
}

// same 核对锁版本和全部明细，查询顺序改变不能造成新阻碍。
func (b MoveBlock) same(now MoveBlock) bool {
	if b.Pending || b.Issue != now.Issue || b.NaturalLast != now.NaturalLast || len(b.Hits) != len(now.Hits) {
		return false
	}
	counts := make(map[MoveHit]int)
	for _, h := range b.Hits {
		counts[h]++
	}
	// 完全相同的多条记录也必须逐条配平。
	for _, h := range now.Hits {
		if counts[h] < 1 {
			return false
		}
		counts[h]--
	}
	return true
}
