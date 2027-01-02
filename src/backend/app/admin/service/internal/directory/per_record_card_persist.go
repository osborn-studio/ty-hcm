// 整卡同一事务关旧开新，只变更当前工作使用关系，不复制密文或重算到期日。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"slices"
)

// persistCard 先记合拆修订和实际映射，再处理整卡。换过卡的按两边各自归属，拆回已过期的只结束引用。
func (z *recordCheck) persistCard(log *changeBatch) error {
	if z.swap != nil {
		return z.persistSwap(log)
	}
	if z.card == nil {
		return nil
	}
	if err := z.endCards(log); err != nil {
		return err
	}
	if len(z.card.Uses) == 0 {
		return nil
	}
	return z.carryCard(log)
}

// carryCard 引用原密文另立一版，保留原用途中仍有效的部分，不新增或延长任何使用许可。
func (z *recordCheck) carryCard(log *changeBatch) error {
	if z.plan.Card != z.card.Original.ID {
		return ErrConflict
	}
	dest, err := z.Tx.HcmPerProfile.Create().SetTenantID(z.q.Tenant).SetPersonID(z.to.ID).SetFieldCode("CARD").
		SetActiveFrom(z.Now).SetEdition(z.nextCardEdition()).SetSecretID(*z.card.Original.SecretID).SetCommandID(log.cmd).SetRevisionID(z.row.ID).Save(z.ctx)
	if err != nil {
		return err
	}
	log.add("PROFILE", dest.ID, dest.Version)
	return z.repointUses(log, dest)
}

// endCards 执行前已核实唯一在用卡，目标存在已过期现值也要先结束其区间。
func (z *recordCheck) endCards(log *changeBatch) error {
	var ids []int64
	for _, row := range z.facts.Profiles {
		if row.FieldCode != "CARD" || row.ActiveUntil != nil {
			continue
		}
		if !row.ActiveFrom.Before(z.Now) || row.ID != z.card.Current.ID && row.PersonID != z.to.ID {
			return ErrConflict
		}
		ids = append(ids, row.ID)
		log.closeRow("PROFILE", row.ID, row.Version)
	}
	if !slices.Contains(ids, z.card.Current.ID) {
		return ErrConflict
	}
	// 整批关旧失败时回滚本次所有变化。
	n, err := z.Tx.HcmPerProfile.Update().Where(p.TenantID(z.q.Tenant), p.IDIn(ids...), p.FieldCode("CARD"), p.ActiveUntilIsNil()).
		SetActiveUntil(z.Now).SetUpdatedAt(z.Now).AddVersion(1).Save(z.ctx)
	if err == nil && n != len(ids) {
		return ErrConflict
	}
	return err
}

// nextCardEdition 只从目标档案的原有版本续号。
func (z *recordCheck) nextCardEdition() int64 {
	var edition int64
	for _, row := range z.facts.Profiles {
		if row.PersonID == z.to.ID && row.FieldCode == "CARD" {
			edition = max(edition, row.Edition)
		}
	}
	return edition + 1
}

// repointUses 份额、原始任职、截止时刻都不改变。已清、已失效的历史行保留旧引用。
func (z *recordCheck) repointUses(log *changeBatch, dest *ent.HcmPerProfile) error {
	c := z.card
	n, err := z.Tx.HcmPerRetention.Update().Where(r.TenantID(z.q.Tenant), r.ProfileID(c.Current.ID), r.SecretID(*dest.SecretID),
		r.IDIn(c.Uses...), r.State("OPEN"), r.ClosedAtIsNil(), r.EmploymentIDNotNil()).SetProfileID(dest.ID).AddVersion(1).SetUpdatedAt(z.Now).Save(z.ctx)
	if err != nil {
		return err
	}
	if n != len(c.Uses) {
		return ErrConflict
	}
	// 逐份登记原用途的版本变化，拆回时仍能追溯。
	for _, u := range z.facts.Retentions {
		if slices.Contains(c.Uses, u.ID) {
			log.closeRow("RETENTION", u.ID, u.Version)
		}
	}
	return nil
}
