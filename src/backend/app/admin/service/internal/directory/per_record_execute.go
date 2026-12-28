// 合拆执行沿用原审批、原指令和权威回查，不重新选择原件或审批人。
package directory

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// pairPeriods 归属当天还须核两侧全部雇主锁，历史岗位与考勤工资不作追改。
func (t *entryExecution) pairPeriods(w *perstore.ExecutionPeriods) error {
	if t.body.Term == nil || t.body.Term.Day != w.From.Format(time.DateOnly) {
		return ErrConflict
	}
	// 原根与保留根共用全部人事锁，不把合拆视为普通异动。
	w.Business = "PER"
	until := w.From.AddDate(0, 0, 1)
	w.Until = &until
	for _, r := range t.body.Pair.Scope {
		if !slices.Contains(w.Companies, r.Company) {
			w.Companies = append(w.Companies, r.Company)
		}
	}
	return nil
}

// approvedPair 从原核准记录取实际结论，再按当前资料和授权判断该结论还能否执行。
func (z *recordCheck) approvedPair() error {
	if err := z.verifyPairSource(); err != nil {
		return err
	}
	if err := z.parties(); err != nil {
		return err
	}
	// 执行方不读号码，原核准依据须仍然可用。
	if z.check.From.Use == "AVAILABLE" || z.check.To.Use == "AVAILABLE" {
		view, err := z.identityGrant()
		if err != nil {
			return err
		}
		if err = view.CheckAvailability(z.ctx, z.Tx); err != nil {
			return err
		}
	}
	old, err := z.readEvidence(z.row.ID, "APPROVER")
	if err != nil {
		return err
	}
	return z.checkAdoption(old)
}

// checkAdoption 批准后任一前件变化都须停办。
func (z *recordCheck) checkAdoption(old pairEvidence) error {
	k := &z.check
	if !sameMaterial(k.From, old.From) || !sameMaterial(k.To, old.To) || orgDigest(k.Traces) != orgDigest(old.Traces) {
		return ErrConflict
	}
	// 不重放临时输入，也不能用当前批准人取代当次批准人。
	k.From, k.To, k.Selected = old.From, old.To, old.Selected
	k.Result, k.clearance = "PENDING", clearPair
	z.plan = k.Review()
	if z.plan.State != "READY" || orgDigest(z.plan) != orgDigest(old.Plan) {
		return ErrConflict
	}
	return nil
}

// sameMaterial 仅去除需要从批准凭据取得的当面核实结论，当前原始事实逐项保留。
func sameMaterial(f, old ResolutionFile) bool {
	return f.ID == old.ID && f.Key == old.Key && orgDigest(f.Jobs) == orgDigest(old.Jobs) && f.Document == old.Document &&
		f.ValidUntil.Equal(old.ValidUntil) && f.Use == old.Use && f.CurrentID == old.CurrentID && f.Card == old.Card && f.CardBasis == old.CardBasis
}
