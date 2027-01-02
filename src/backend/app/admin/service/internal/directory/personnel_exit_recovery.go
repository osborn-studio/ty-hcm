// 跨日只采用现有资料版，旧停权结果须已核清。
package directory

import (
	"fmt"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// checkCutReceipt 不以计划日期代替实际结果。未明结果仅允许按投递号另行核实。
func (v *exitReview) checkCutReceipt() error {
	ref, err := v.exitCutProof(v.cut)
	if err != nil {
		return err
	}
	if ref == "" {
		return ErrConflict
	}
	v.cutReceipt = ref
	return nil
}

// recoverExit 在批准事务内先核现卡和各公司的有效工作，再判两人的原绑定范围。
func (v *exitReview) recoverExit(actor flow.Actor) error {
	r, err := v.loadRecovery()
	if err != nil {
		return err
	}
	// 依据去掉精确时钟，保留业务日和现行资料引用。
	r.At = time.Time{}
	v.recovery = r
	if v.link.Action == "RESTORE_EXIT" {
		return nil
	}
	return v.recoveryScope(actor)
}

// recoveryFrom 按原截止和办理时刻定出核查起点，已过去的更正只补历史。
func (l exitLink) recoveryFrom(a per.ExitArrangement, now time.Time) (*perstore.ExitRecovery, error) {
	today, err := exitDay(a, now)
	if err != nil {
		return nil, err
	}
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return nil, err
	}
	last, err := time.Parse(time.DateOnly, a.LastDay)
	if err != nil {
		return nil, err
	}
	// 原末日次日起失效，当天及以后仍在职的才需要核现行资料。
	r := &perstore.ExitRecovery{Day: day, At: now, From: last.AddDate(0, 0, 1)}
	r.HistoryOnly = l.Action == "RESTORE_EXIT" && !l.Revoke && l.Last < today
	return r, nil
}

// loadRecovery 从原失效日开始检查，遇在办时需独立核实可见范围。
func (v *exitReview) loadRecovery() (*perstore.ExitRecovery, error) {
	r, err := v.link.recoveryFrom(v.arrangement(), v.Now)
	if err != nil {
		return nil, err
	}
	if err = r.Load(v.ctx, v.Tx, v.owners.docket); err != nil {
		// 仅对已定位的原单生成权限提示。
		if r.BlockingRevision > 0 {
			return nil, v.blockedBy(r.BlockingRevision)
		}
		return nil, err
	}
	return r, nil
}

// recoveryScope 申请环节只核实际经办的完整范围。
func (v *exitReview) recoveryScope(actor flow.Actor) error {
	if !v.exitScope(actor, strings.ToLower(v.link.Action), "submit", "DRAFT") {
		return ErrForbidden
	}
	return nil
}

// changeSigners 选中原店来源后再逐店核对当前双方，不能用另一个候选人的授权补足。
func (v *exitReview) changeSigners(t *approvalTicket) error {
	if err := v.requireExitCheck(t); err != nil {
		return err
	}
	if t.pool == nil || t.pool.chosen == nil || t.pool.chosen.Candidate.Assignee != workActor(v.me) {
		return ErrConflict
	}
	if v.recovery == nil {
		return nil
	}
	// 直接办理与代理采用同一原店选中来源。
	c := t.pool.chosen.Candidate
	for _, a := range []flow.Actor{c.Assignee, c.Principal} {
		if !v.exitScope(a, "approve", "approve", "PENDING") {
			return ErrForbidden
		}
	}
	return nil
}

// exitScope 逐项检查当前各店完整授权，不拼接不同对象的字段。
func (v *exitReview) exitScope(a flow.Actor, action, node, state string) bool {
	m := v.team.Members[a.MemberID]
	if m == nil || workActor(m) != a {
		return false
	}
	q := v.approvalRequest(m, action, node, state)
	if action == "restore_exit_approve" {
		q.Action, q.Flow = action, "approve"
	}
	// 恢复所需权限按实际办理日逐店核验。
	q.Date = v.recovery.Day.Format(time.DateOnly)
	for _, s := range v.recovery.Segments {
		if s.EmploymentID != v.job.ID && s.ValidUntil != nil && !s.ValidUntil.After(v.recovery.Day) {
			continue
		}
		if !v.exitStore(a, q, fmt.Sprint(s.OrgID)) {
			return false
		}
	}
	return len(v.recovery.Segments) > 0
}

// exitStore 当前授权目录决定门店对象，不接收用户传入的范围。
func (v *approvalTicket) exitStore(a flow.Actor, q policy.Request, key string) bool {
	for _, it := range personnelItems(v.team.Catalog) {
		if it.Action != q.Action {
			continue
		}
		for _, o := range it.Objects {
			if o.Kind == "STORE" && o.Key == key && o.Group == "" {
				q.Objects = []string{o.ID}
				return v.storePermit(v.team.Members[a.MemberID], q, key)
			}
		}
	}
	return false
}

// guardExitExecution 旧执行路径不得绕过关联互斥、换代或补查后确认。
func (t *entryExecution) guardExitExecution(action string) error {
	// 旧尝试只能按原号核实，禁止在第二事务重新投递。
	if t.business() != "EXIT" || action == "CHECK" {
		return nil
	}
	c, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, t.registered.Docket, 0)
	if err != nil {
		return err
	}
	if c == nil || busy != (per.ExitInterlock{}) || action == "DISPATCH" {
		return ErrConflict
	}
	return nil
}
