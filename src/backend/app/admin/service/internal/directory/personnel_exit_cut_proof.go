// 已安排和已实际停权的凭证核对共用一条规则，替代只继承可核实的原始成功。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/per"
)

// exitCutProof 仅未发起且未租用返回空引用；结果不明、凭证不合一律暂停。
func (t *approvalTicket) exitCutProof(cut *ent.HcmPerExitCurrent) (string, error) {
	if cut == nil || cut.CutKey == nil || cut.State != "PENDING" || cut.ClosedAt != nil {
		return "", ErrConflict
	}
	schedule := per.ExitSchedule{Tenant: t.Actor.TenantID, Employment: t.body.Term.Job, State: "PENDING", LastDay: cut.LastDay.Format(time.DateOnly), Zone: t.team.Book.TimeZone}
	st, err := schedule.At(t.Now)
	if err != nil {
		return "", err
	}
	r, err := t.Tx.HcmPerDelivery.Query().Where(d.TenantID(cut.TenantID), d.BookID(cut.BookID), d.Kind("EXIT_CUT"),
		d.TargetRef(fmt.Sprint(cut.EmploymentID)), d.InstructionKey(*cut.CutKey)).ForShare().Only(t.ctx)
	if err != nil {
		return "", termLookupError(err)
	}
	// 临时重试时刻不是核准的生效日期。
	if r.LeaseUntil != nil || !r.NextAt.Equal(st.Cutoff) {
		return "", ErrConflict
	}
	if cut.CutAt == nil {
		return unusedExitCut(cut, r, st.Cutoff)
	}
	return t.exitCutSuccess(cut, r, st.Cutoff)
}

// unusedExitCut 只有本代零次尝试且未收到结果的意图可转接。
func unusedExitCut(cut *ent.HcmPerExitCurrent, r *ent.HcmPerDelivery, due time.Time) (string, error) {
	if r.State != "PENDING" || r.Attempt != 0 || r.ReceiptKey != nil || r.ReceiptRef != nil || valueOf(r.RevisionID) != cut.RevisionID || r.PayloadDigest != exitIntentDigest(cut, due) {
		return "", ErrConflict
	}
	return "", nil
}

// exitCutSuccess 实际时刻不能早于本代截止，指令和成功回执必须同源。
func (t *approvalTicket) exitCutSuccess(cut *ent.HcmPerExitCurrent, r *ent.HcmPerDelivery, due time.Time) (string, error) {
	if cut.CutAt.Before(due) || cut.CutAt.After(t.Now) || r.State != "SUCCESS" || r.Attempt < 1 || !per.TermReference(valueOf(r.ReceiptKey)) || !per.TermReference(valueOf(r.ReceiptRef)) {
		return "", ErrConflict
	}
	// 替代后的成功仍按执行停权时的原修订验摘要。
	src := cut
	if valueOf(r.RevisionID) != cut.RevisionID {
		var err error
		src, err = t.exitCutOrigin(cut, valueOf(r.RevisionID))
		if err != nil {
			return "", err
		}
	}
	if r.PayloadDigest != exitIntentDigest(src, due) {
		return "", ErrConflict
	}
	return *r.ReceiptRef, nil
}

// exitCutOrigin 只沿同工作、同代、同实际时刻且已替代的前件回溯，断链或循环均拒绝。
func (t *approvalTicket) exitCutOrigin(cut *ent.HcmPerExitCurrent, revision int64) (*ent.HcmPerExitCurrent, error) {
	rows, err := t.Tx.HcmPerExitCurrent.Query().Where(c.TenantID(cut.TenantID), c.BookID(cut.BookID), c.EmploymentID(cut.EmploymentID),
		c.CutKey(*cut.CutKey), c.CutoffEpoch(cut.CutoffEpoch), c.LastDay(cut.LastDay), c.CutAt(*cut.CutAt), c.State("REPLACED"), c.ClosedAtNotNil()).Order(ent.Asc(c.FieldID)).ForShare().All(t.ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*ent.HcmPerExitCurrent{}
	for _, p := range rows {
		byID[p.ID] = p
	}
	// 按前件号验证每一跳，不能仅凭相同指令号拿另一份工作的回执。
	for p := byID[valueOf(cut.PriorID)]; p != nil; p = byID[valueOf(p.PriorID)] {
		if p.RevisionID == revision {
			return p, nil
		}
		delete(byID, p.ID)
	}
	return nil, ErrConflict
}
