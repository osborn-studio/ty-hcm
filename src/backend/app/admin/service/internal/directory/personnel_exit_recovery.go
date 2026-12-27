// 跨日只采用现有资料版，旧停权结果须已核清。
package directory

import (
	"fmt"
	"strings"
	"time"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// checkCutReceipt 不以计划日期代替实际结果。未明结果仅允许按投递号另行核实。
func (v *exitReview) checkCutReceipt() error {
	c := v.cut
	if c.CutAt == nil || c.CutAt.After(v.Now) {
		return ErrConflict
	}
	r, err := v.Tx.HcmPerDelivery.Query().Where(d.TenantID(c.TenantID), d.BookID(c.BookID), d.Kind("EXIT_CUT"),
		d.TargetRef(fmt.Sprint(c.EmploymentID)), d.InstructionKey(*c.CutKey), d.State("SUCCESS")).ForShare().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	if r.ReceiptKey == nil || r.ReceiptRef == nil || !per.TermReference(*r.ReceiptRef) {
		return ErrConflict
	}
	v.cutReceipt = *r.ReceiptRef
	return nil
}

// recoverExit 在批准事务内先核现卡和各公司的有效工作，再判两人的原绑定范围。
func (v *exitReview) recoverExit(actor flow.Actor) error {
	st, err := v.arrangement().At(v.Now)
	if err != nil {
		return err
	}
	day, err := time.Parse(time.DateOnly, v.Now.In(st.Cutoff.Location()).Format(time.DateOnly))
	if err != nil {
		return err
	}
	r := &perstore.ExitRecovery{Day: day, At: v.Now, From: v.cut.LastDay.AddDate(0, 0, 1)}
	r.HistoryOnly = v.link.Action == "RESTORE_EXIT" && !v.link.Revoke && v.link.Last < day.Format(time.DateOnly)
	if err = r.Load(v.ctx, v.Tx, v.owners.docket); err != nil {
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

// recoveryScope 直接审批和提出分别校验。
func (v *exitReview) recoveryScope(actor flow.Actor) error {
	if !v.exitScope(actor, strings.ToLower(v.link.Action), "submit", "DRAFT") {
		return ErrForbidden
	}
	if actor != workActor(v.me) && !v.exitScope(workActor(v.me), "approve", "approve", "PENDING") {
		return ErrForbidden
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
func (v *exitReview) exitStore(a flow.Actor, q policy.Request, key string) bool {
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
	// 旧指令已投递的第二笔事务只按原尝试收取回执。
	if t.business() != "EXIT" || action == "CHECK" || t.current.State == "CHECKING" {
		return nil
	}
	c, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, t.registered.Docket, 0)
	if err != nil {
		return err
	}
	if c == nil || busy != (per.ExitInterlock{}) || action == "DISPATCH" && (c.CutoffEpoch != 1 || c.CutAt != nil) {
		return ErrConflict
	}
	return nil
}
