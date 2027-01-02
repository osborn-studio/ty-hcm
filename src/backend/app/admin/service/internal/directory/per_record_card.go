// 只换整卡的当前归属引用。原主、密文、工作范围和计期沿用原版。
package directory

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// cardTransfer 拆回按原批准项找出当时的转入引用，禁止改用后来的另一版本。
type cardTransfer struct {
	Original *ent.HcmPerProfile // 最初获准转出的现值
	Current  *ent.HcmPerProfile // 正在结束的引用
	Uses     []int64            // 仍有效的原工作用途
}

// reconcileCards 先核原始现值版本，再区分已清除和仍有效的工作用途。
func (z *recordCheck) reconcileCards() error {
	k := &z.check
	if err := k.reconcileFacts(z.approvalTicket, z.facts); err != nil {
		return err
	}
	if err := z.originalCard(); err != nil {
		return err
	}
	cards, err := z.liveCards()
	if err != nil {
		return err
	}
	// 不按银行名或卡号分项选用。
	if err = z.nameStore().CheckResolutionCards(z.ctx, z.Tx, cards); err != nil {
		return err
	}
	if len(cards) == 2 {
		basis := orgDigest(k.From.Card, k.To.Card)
		k.From.CardBasis, k.To.CardBasis = basis, basis
	}
	return z.restorable()
}

// originalCard 只有原核准时确实转移过卡引用的拆回才需要定位转入版。
func (z *recordCheck) originalCard() error {
	k := &z.check
	if k.Kind != "SPLIT" {
		return nil
	}
	if len(k.Prior) == 0 {
		return ErrConflict
	}
	// 反向去向来自同一批准版本。
	old, err := z.readEvidence(k.Prior[0].RevisionID, "APPROVER")
	if err != nil {
		return err
	}
	if old.From.ID != k.To.ID || old.To.ID != k.From.ID {
		return ErrConflict
	}
	k.Original = old.Traces
	// 合并后换过卡的按两边各自归属处理，没换过的仍原样还回。
	if err = z.changedCards(old); err != nil || z.swap != nil {
		return err
	}
	return z.traceCarry(old)
}

// traceCarry 仅转出方原先独有的在用卡需要还原。
func (z *recordCheck) traceCarry(old pairEvidence) error {
	k := &z.check
	if old.Plan.Card == 0 || old.Plan.Card != old.From.Card || old.To.Card != 0 {
		return nil
	}
	// 原主不能已有另一张现卡，当前指向必须仍为合并所生。
	a, b := z.profileByID(old.From.Card), z.profileByID(k.From.Card)
	if k.To.Card != 0 || !carriedVersion(a, b, k) {
		return ErrConflict
	}
	z.card = &cardTransfer{Original: a, Current: b}
	k.From.Card, k.To.Card = 0, a.ID
	return nil
}

// carriedVersion 归属、原件、修订和起止点都须相接。换过卡的已另按各自归属处理，不会走到这里。
func carriedVersion(a, b *ent.HcmPerProfile, k *ResolutionReview) bool {
	return a != nil && b != nil && a.FieldCode == "CARD" && b.FieldCode == "CARD" && a.PersonID == k.To.ID && b.PersonID == k.From.ID &&
		a.ActiveUntil != nil && a.ActiveUntil.Equal(b.ActiveFrom) && b.ActiveUntil == nil && valueOf(b.RevisionID) == k.Prior[0].RevisionID &&
		b.Version == 1 && a.SecretID != nil && *a.SecretID == valueOf(b.SecretID)
}

// profileByID 只能从已冻结的双方资料中定位。
func (z *recordCheck) profileByID(id int64) *ent.HcmPerProfile {
	for _, r := range z.facts.Profiles {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// liveCards 关停的旧项不能阻挡唯一在用卡，未知的使用关系则不自动忽略。
func (z *recordCheck) liveCards() ([]data.ResolutionCard, error) {
	k := &z.check
	var cards []data.ResolutionCard
	for _, side := range []*ResolutionFile{&k.From, &k.To} {
		r, err := z.checkCardUse(side)
		if err != nil {
			return nil, err
		}
		// 合并后已清除的用途也只能留作历史。
		if len(r.Uses) == 0 {
			side.Card = 0
			continue
		}
		cards = append(cards, r)
	}
	// 只有原转出方仍在用、保留人没有在用卡，才需新增一个引用。
	if k.Kind == "MERGE" && k.From.Card != 0 && k.To.Card == 0 {
		p := z.profileByID(k.From.Card)
		z.card = &cardTransfer{Original: p, Current: p, Uses: cards[0].Uses}
	}
	return cards, nil
}

// checkCardUse 只认属于原工作的当前份额，不能用其他原单和历史用途恢复已清的整卡。
func (z *recordCheck) checkCardUse(f *ResolutionFile) (data.ResolutionCard, error) {
	var r data.ResolutionCard
	if f.Card == 0 {
		return r, nil
	}
	p := z.profileByID(f.Card)
	if z.card != nil && z.card.Original.ID == f.Card {
		p = z.card.Current
	}
	if p == nil || p.SecretID == nil {
		return r, ErrConflict
	}
	// 用途只跟原工作走，转入版不能借用新根的其他工作。
	r.Owner, r.Secret = f.ID, *p.SecretID
	if known := z.gatherCardUses(f, p, &r); f.active() && !known {
		return r, ErrConflict
	}
	if z.card != nil && z.card.Current.ID == p.ID {
		z.card.Uses = r.Uses
	}
	return r, nil
}

// gatherCardUses 同一份现值只接续原有工作和用途。
func (z *recordCheck) gatherCardUses(f *ResolutionFile, p *ent.HcmPerProfile, r *data.ResolutionCard) bool {
	known := false
	for _, u := range z.facts.Retentions {
		if valueOf(u.ProfileID) != p.ID || u.SecretID != r.Secret || u.EmploymentID == nil || u.ScopeKey != fmt.Sprintf("profile:%d:CARD", *u.EmploymentID) {
			continue
		}
		// 终止的工作用途只作历史，不计入当前整卡。
		known = true
		if z.openUse(u) && activeCardJob(f, *u.EmploymentID) {
			r.Uses = append(r.Uses, u.ID)
		}
	}
	return known
}

// activeCardJob 按工作本身确定合法用途，不能从另一家公司借用。
func activeCardJob(f *ResolutionFile, id int64) bool {
	for _, job := range f.Jobs {
		if job.ID == id {
			return job.Active
		}
	}
	return false
}
