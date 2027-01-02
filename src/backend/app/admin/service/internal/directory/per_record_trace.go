// 服务端按实际原主逐版给出前后归属，拆回只消费同一批准修订的清单。
package directory

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// ownershipTraces 不允许拆回时新增目标或依据当前资料杜撰原始去向。
func (z *recordCheck) ownershipTraces() error {
	k := &z.check
	if k.Kind == "MERGE" {
		z.mergeTraces()
		return nil
	}
	return z.reverseTraces(k.Original)
}

// mergeTraces 资料、原标记和使用权都保持原始引用，前后映射以本人记录和核准修订区分。
func (z *recordCheck) mergeTraces() {
	owners := map[int64]int64{}
	for _, p := range z.facts.Profiles {
		// 合并和换卡派生的版本不在原清单内，撤销只对照原始归属。
		if owner, derived := z.derivedCard(p.ID); derived {
			owners[p.ID] = owner
			continue
		}
		owners[p.ID] = p.PersonID
		// 证件标记与它的资料版本分别保留核对依据。
		table := "PROFILE"
		if p.FieldCode == "CARD" {
			table = "CARD"
		}
		z.trace(table, p, p.FieldCode)
		if p.FieldCode == "ID" && p.SecretID != nil {
			z.trace("MARKER", p, "ID")
		}
	}
	z.traceUses(owners)
}

// derivedCard 转入版的用途仍属原主。合并后新换的卡没有原归属，返回零即不列入对照。
func (z *recordCheck) derivedCard(id int64) (int64, bool) {
	if z.check.Kind != "SPLIT" {
		return 0, false
	}
	if z.card != nil && id == z.card.Current.ID {
		return z.card.Original.PersonID, true
	}
	if z.swap == nil {
		return 0, false
	}
	if z.swap.carried != nil && id == z.swap.carried.ID {
		return z.to.ID, true
	}
	return 0, z.swap.changed[id]
}

// traceUses 记录每份许可的原主和到期状态。
func (z *recordCheck) traceUses(owners map[int64]int64) {
	for _, u := range z.facts.Retentions {
		owner := owners[valueOf(u.ProfileID)]
		if owner == 0 {
			continue
		}
		z.check.Traces = append(z.check.Traces, ResolutionTrace{Table: "USE", Record: u.ID, Version: u.Version, Owner: owner, Root: z.to.ID,
			Usage: u.ScopeKey, Before: 2 * u.ID, After: 2*z.row.ID + 1, Closed: !z.openUse(u)})
	}
}

// trace 使用偶数表示原记录、奇数表示映射修订，避免两个独立编号域相同。
func (z *recordCheck) trace(table string, p *ent.HcmPerProfile, usage string) {
	z.check.Traces = append(z.check.Traces, ResolutionTrace{Table: table, Record: p.ID, Version: p.Version, Owner: p.PersonID, Root: z.to.ID,
		Usage: usage, Before: 2 * p.ID, After: 2*z.row.ID + 1, Closed: p.ActiveUntil != nil || p.SecretID == nil})
}

// reverseTraces 失效、撤销或已清用途继续关闭，不能通过撤销合并重开。
func (z *recordCheck) reverseTraces(old []ResolutionTrace) error {
	z.mergeTraces()
	now := traceIndex(z.check.Traces)
	z.check.Traces = nil
	if len(old) != len(now) {
		return ErrConflict
	}
	// 逐项比对原主，清除后的用途不得重新开放。
	for _, r := range old {
		v := now[traceKey{r.Table, r.Record, r.Usage}]
		if err := z.normalizeCard(r, &v); err != nil {
			return err
		}
		if v.Owner != r.Owner || r.Closed && !v.Closed || !v.Closed && v.Version != r.Version {
			return ErrConflict
		}
		r.Root, r.Before, r.After, r.Closed = r.Owner, r.After, r.Before, v.Closed
		z.check.Traces = append(z.check.Traces, r)
	}
	return nil
}

// normalizeCard 原卡因转入新根正常结束一版，工作份额只允许当时切换引用引起的那次升版。
func (z *recordCheck) normalizeCard(old ResolutionTrace, now *ResolutionTrace) error {
	c := z.card
	if c == nil {
		return nil
	}
	if old.Table == "CARD" && old.Record == c.Original.ID {
		now.Closed = len(c.Uses) == 0
	} else if old.Table != "USE" || !slices.Contains(c.Uses, old.Record) {
		return nil
	}
	// 已清除的用途不可重开，其他后续变化应另行核清。
	if old.Closed || now.Version != old.Version+1 {
		return ErrConflict
	}
	now.Version = old.Version
	return nil
}
