// 合并后换过工资卡再拆开，主档留用新卡，拆出去的只恢复自己合并前的卡，恢复不了的按待补处理。
package directory

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"google.golang.org/protobuf/proto"
)

// cardReminder 拆开生效后在工作台显示的提醒。
const cardReminder = "请核对两边的工资卡"

// cardSwap 两边各自的整卡去向，全部由锁内版本和核准的换卡单推出。
type cardSwap struct {
	changed  map[int64]bool     // 合并后核准换卡产生的版本
	current  int64              // 主档留用的新卡版本
	carried  *ent.HcmPerProfile // 合并时转入主档、换卡时已停用的版本
	original *ent.HcmPerProfile // 拆出去的那份合并前的卡，恢复不了时为空
	uses     []data.ProfileUse  // 原卡恢复后可用的在职工作
}

// changedCards 原清单以外的整卡版本只能来自本次合并的转入或已核准的换卡，其他来源一律停办。
func (z *recordCheck) changedCards(old pairEvidence) error {
	known, swap := map[int64]bool{}, &cardSwap{changed: map[int64]bool{}}
	for _, t := range old.Traces {
		known[t.Record] = known[t.Record] || t.Table == "CARD"
	}
	var revisions []int64
	for _, p := range z.facts.Profiles {
		if p.FieldCode != "CARD" || known[p.ID] {
			continue
		}
		if p.PersonID != z.from.ID || p.RevisionID == nil || p.SecretID == nil {
			return ErrConflict
		}
		// 合并修订只派生转入的那一版。
		if *p.RevisionID == z.check.Prior[0].RevisionID {
			swap.carried = p
			continue
		}
		swap.changed[p.ID] = true
		revisions = append(revisions, *p.RevisionID)
	}
	return z.acceptSwap(swap, revisions, old)
}

// acceptSwap 主档在用的必须就是核准的新卡，拆出去的那份在合并期间不得另有在用卡。
func (z *recordCheck) acceptSwap(swap *cardSwap, revisions []int64, old pairEvidence) error {
	k := &z.check
	if len(revisions) == 0 {
		return nil
	}
	if !swap.changed[k.From.Card] || k.To.Card != 0 {
		return ErrConflict
	}
	// 每张新卡都要有另一位 HR 的核对结论，缺一份就不能当作换卡。
	n, err := z.Tx.HcmPerReview.Query().Where(rv.TenantID(z.q.Tenant), rv.Kind("CARD"), rv.RevisionIDIn(revisions...),
		rv.State("PASSED"), rv.Verdict("CONFIRMED")).Count(z.ctx)
	if err != nil {
		return err
	}
	if n != len(revisions) {
		return ErrConflict
	}
	swap.current = k.From.Card
	z.swap, k.Changed = swap, true
	return z.originalUses(old)
}

// originalUses 只认合并前自己的卡，以及因换卡在同一时刻停用的工作用途。
func (z *recordCheck) originalUses(old pairEvidence) error {
	if old.From.Card == 0 {
		return nil
	}
	p := z.profileByID(old.From.Card)
	last := p
	if z.swap.carried != nil {
		last = z.swap.carried
	}
	if !replacedCard(p, last, z.to.ID) {
		return ErrConflict
	}
	z.swap.original, z.swap.uses = p, z.replacedUses(last)
	return nil
}

// replacedUses 合并时转走的用途已指向转入版，停用时刻按最后所在的版本核对。
func (z *recordCheck) replacedUses(last *ent.HcmPerProfile) []data.ProfileUse {
	var out []data.ProfileUse
	for _, work := range z.works {
		for _, u := range z.facts.Retentions {
			if valueOf(u.ProfileID) == last.ID && u.SecretID == valueOf(last.SecretID) && z.replacedUse(u, work.Work, *last.ActiveUntil) {
				// 清除期限沿用原用途，不因恢复而延长。
				work.Due = u.DueAt
				out = append(out, work)
			}
		}
	}
	return out
}

// replacedCard 原卡必须是拆出去那份自己的版本，已在换卡时停用，转入版沿用同一份密文并首尾相接。
func replacedCard(p, last *ent.HcmPerProfile, owner int64) bool {
	if p == nil || p.FieldCode != "CARD" || p.PersonID != owner || p.SecretID == nil || p.ActiveUntil == nil || last.ActiveUntil == nil {
		return false
	}
	return p.ID == last.ID || *p.SecretID == valueOf(last.SecretID) && p.ActiveUntil.Equal(last.ActiveFrom)
}

// replacedUse 到期、清除或另因离职结束的用途不恢复，只接回换卡那一刻停用的。
func (z *recordCheck) replacedUse(u *ent.HcmPerRetention, work int64, at time.Time) bool {
	return valueOf(u.EmploymentID) == work && activeCardJob(&z.check.To, work) && u.ScopeKey == fmt.Sprintf("profile:%d:CARD", work) &&
		u.State == "OPEN" && u.ClosedAt == nil && u.UseUntil != nil && u.UseUntil.Equal(at) && (u.DueAt == nil || z.Now.Before(*u.DueAt))
}

// restorable 密文已清除或没有可接回的工作时不恢复，拆开后按待补处理，也不借用新卡。
func (z *recordCheck) restorable() error {
	s := z.swap
	if s == nil || s.original == nil || len(s.uses) == 0 {
		return nil
	}
	ok, err := z.nameStore().RestorableCard(z.ctx, z.Tx, data.ResolutionCard{Owner: z.to.ID, Secret: *s.original.SecretID})
	if err != nil || !ok {
		return err
	}
	z.check.To.Card = s.original.ID
	return nil
}

// persistSwap 先收回拆出去的工作对新卡的使用，再用原密文另立一版。新卡版本和历史都不改。
func (z *recordCheck) persistSwap(log *changeBatch) error {
	if err := z.releaseNewCard(log); err != nil {
		return err
	}
	s, card := z.swap, z.check.To.Card
	if card == 0 {
		return nil
	}
	if s.original == nil || card != s.original.ID {
		return ErrConflict
	}
	// 与换卡共用同一入口，续号、归属和用途核对一致。
	a := data.ProfileAdoption{Keys: z.nameStore().Keys, Tenant: z.q.Tenant, Person: z.to.ID, Field: "CARD", Secret: *s.original.SecretID,
		Revision: &z.row.ID, Command: log.cmd, At: z.Now, Uses: s.uses}
	row, err := data.AdoptProfile(z.ctx, z.Tx, a)
	if err != nil {
		return err
	}
	log.add("PROFILE", row.ID, row.Version)
	return nil
}

// releaseNewCard 只结束拆出去那份工作的用途，主档自己的工作照常使用新卡。
func (z *recordCheck) releaseNewCard(log *changeBatch) error {
	var ids []int64
	for _, u := range z.facts.Retentions {
		if valueOf(u.ProfileID) == z.swap.current && u.EmploymentID != nil && z.openUse(u) && slices.Contains(z.check.To.workIDs(), *u.EmploymentID) {
			ids = append(ids, u.ID)
			log.closeRow("RETENTION", u.ID, u.Version)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 少结束一份就整笔回滚，不留两张现用卡。
	n, err := z.Tx.HcmPerRetention.Update().Where(r.TenantID(z.q.Tenant), r.IDIn(ids...), r.State("OPEN"), r.ClosedAtIsNil()).
		SetUseUntil(z.Now).SetUpdatedAt(z.Now).AddVersion(1).Save(z.ctx)
	if err == nil && n != len(ids) {
		return ErrConflict
	}
	return err
}

// cardItems 换过卡才写明拆开后两边各用哪张，只给结论，不显示卡号。已离职且无卡可恢复的一侧不列。
func (z *recordCheck) cardItems(out *api.RecordPairInventory) {
	if z.swap == nil {
		return
	}
	k := &z.check
	kept, restored := "NEW", "ORIGINAL"
	if k.From.Card == 0 && k.From.active() {
		kept = "MISSING"
	}
	out.Items = append(out.Items, &api.RecordPairItem{Category: "CARD", Reference: kept, Recipient: z.r.From, Name: compareText(z.from.DisplayName)})
	// 拆出去的那份只有恢复原卡和待补两种结果。
	if k.To.Card == 0 {
		restored = "MISSING"
	}
	if k.To.Card != 0 || k.To.active() {
		out.Items = append(out.Items, &api.RecordPairItem{Category: "CARD", Reference: restored, Recipient: z.r.To, Name: compareText(z.to.DisplayName)})
	}
}

// cardReminders 换过卡的拆回单生效后，在经办和审批人各自的工作台提醒核对工资卡，不另发通知。
func (x *workSession) cardReminders(rows []*pageTicket) error {
	splits := appliedSplits(rows)
	if len(splits) == 0 {
		return nil
	}
	// 结论取自批准时的凭据，一次批量读取。
	saved, err := x.Tx.HcmPerEvidence.Query().Where(e.TenantID(int64(x.Actor.TenantID)), e.BookID(x.Actor.BookID),
		e.RevisionIDIn(slices.Collect(maps.Keys(splits))...), e.EventKey("PAIR_APPROVER"), e.Edition(1)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, row := range saved {
		var old pairEvidence
		if json.Unmarshal(row.Basis, &old) == nil && orgDigest(old) == row.Digest && old.Plan.CardCheck {
			splits[row.RevisionID].item.Situation = proto.String(cardReminder)
		}
	}
	return nil
}

// appliedSplits 只取本页已生效的拆回单，按修订定位。
func appliedSplits(rows []*pageTicket) map[int64]*pageTicket {
	splits := map[int64]*pageTicket{}
	for _, p := range rows {
		if term := p.t.body.Term; p.doc.Kind == "RESOLUTION" && p.item.Execution == "APPLIED" && term != nil && term.Value == "SPLIT" {
			splits[p.t.row.ID] = p
		}
	}
	return splits
}
