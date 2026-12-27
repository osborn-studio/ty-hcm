// 资料按原主和实际用途核清。过期或已清的材料不读取，整张工资卡只能核同。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// materials 按原始版本确定本次仍能用于核实的材料，禁止用本人申请代替批准。
func (z *recordCheck) materials() error {
	k := &z.check
	k.From.Use, k.To.Use = "NEVER", "NEVER"
	for _, row := range z.facts.Profiles {
		if row.ActiveUntil != nil || row.ActiveFrom.After(z.Now) {
			continue
		}
		if err := z.currentProfile(row); err != nil {
			return err
		}
	}
	if err := z.reconcileCards(); err != nil {
		return err
	}
	return z.ownershipTraces()
}

// currentProfile 每侧的每一种现值只能选中一个有效版本。
func (z *recordCheck) currentProfile(row *ent.HcmPerProfile) error {
	f := z.side(row.PersonID)
	if f == nil {
		return ErrConflict
	}
	switch row.FieldCode {
	case "ID":
		if f.Document != 0 {
			return ErrConflict
		}
		z.documentUse(f, row)
	case "CARD":
		// 在用卡不允许缺少依据，不能当成无卡继续合并。
		if f.Card != 0 || row.SecretID == nil {
			return ErrConflict
		}
		f.Card = row.ID
	}
	return nil
}

// documentUse 只看该档案实际工作仍在有效期内的证件用途，不延长到期日。
func (z *recordCheck) documentUse(f *ResolutionFile, row *ent.HcmPerProfile) {
	f.Document, f.Use = row.ID, "SEALED"
	if row.SecretID == nil {
		f.Use = "PURGED"
		return
	}
	// 关联到原工作后才可用于当前办理。
	for _, u := range z.facts.Retentions {
		if valueOf(u.ProfileID) != row.ID || u.SecretID != *row.SecretID || !z.openUse(u) {
			continue
		}
		for _, j := range f.Jobs {
			if j.ID != valueOf(u.EmploymentID) || u.ScopeKey != fmt.Sprintf("profile:%d:ID", j.ID) {
				continue
			}
			f.Use = "AVAILABLE"
			f.CurrentID = f.CurrentID || j.Active
			f.ValidUntil = earlierPair(f.ValidUntil, u.UseUntil, u.DueAt)
		}
	}
}

// earlierPair 任一核实前提到期都需重新核对，时间按绝对时刻比较。
func earlierPair(v time.Time, ends ...*time.Time) time.Time {
	for _, end := range ends {
		if end != nil && (v.IsZero() || end.Before(v)) {
			v = end.UTC()
		}
	}
	return v
}

// openUse 即使清除任务尚未到达，也不读取过期用途。
func (z *recordCheck) openUse(u *ent.HcmPerRetention) bool {
	return u.State == "OPEN" && u.ClosedAt == nil && !u.FromAt.After(z.Now) && (u.UseUntil == nil || z.Now.Before(*u.UseUntil)) && (u.DueAt == nil || z.Now.Before(*u.DueAt))
}

// reconcileCards 两份现职整卡各有合法用途时，只比对整项，不把卡号或其指纹返回核对方。
func (z *recordCheck) reconcileCards() error {
	a, b := &z.check.From, &z.check.To
	if a.active() && b.active() && a.Card > 0 && b.Card > 0 {
		err := z.facts.RequireMatchingCards(z.ctx, z.Tx, z.nameStore())
		if err != nil {
			return err
		}
		a.CardBasis, b.CardBasis = orgDigest(a.Card, b.Card), orgDigest(a.Card, b.Card)
	}
	if _, ok := z.check.currentCard(); !ok {
		return ErrConflict
	}
	return z.check.reconcileFacts(z.approvalTicket, z.facts)
}
