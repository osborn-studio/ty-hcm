// 服务端按实际原主逐版给出前后归属，拆回只消费同一批准修订的清单。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// ownershipTraces 不允许拆回时新增目标或依据当前资料杜撰原始去向。
func (z *recordCheck) ownershipTraces() error {
	k := &z.check
	if k.Kind == "MERGE" {
		z.mergeTraces()
		return nil
	}
	if len(k.Prior) == 0 {
		return ErrConflict
	}
	// 从原批准读取清单，不能使用未经审核的经办草稿。
	old, err := z.readEvidence(k.Prior[0].RevisionID, "APPROVER")
	if err != nil {
		return err
	}
	if old.From.ID != k.To.ID || old.To.ID != k.From.ID {
		return ErrConflict
	}
	k.Original = old.Traces
	return z.reverseTraces(old.Traces)
}

// mergeTraces 资料、原标记和使用权都保持原始引用，前后映射以本人记录和核准修订区分。
func (z *recordCheck) mergeTraces() {
	owners := map[int64]int64{}
	for _, p := range z.facts.Profiles {
		owners[p.ID] = p.PersonID
		table := "PROFILE"
		if p.FieldCode == "CARD" {
			table = "CARD"
		}
		z.trace(table, p, p.FieldCode)
		if p.FieldCode == "ID" && p.SecretID != nil {
			z.trace("MARKER", p, "ID")
		}
	}
	// 使用关系不随档案现值一起改写。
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
		if v.Owner != r.Owner || r.Closed && !v.Closed || !v.Closed && v.Version != r.Version {
			return ErrConflict
		}
		r.Root, r.Before, r.After, r.Closed = r.Owner, r.After, r.Before, v.Closed
		z.check.Traces = append(z.check.Traces, r)
	}
	return nil
}
