// 离职改期只改变实际最后工作日，原核准件另按当时的业务日期读取。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
	"time"
)

// linkEvidence 连续替代沿用最初核准日，每次重新绑定现行安排和受理证据。
func (v *replacementCheck) linkEvidence(ev *ent.HcmPerEvidence) *replacementLink {
	day := v.body.Term.Day
	if old := v.body.Replacement; old != nil {
		day = old.SourceDay
	}
	return &replacementLink{Case: v.record.ID, Revision: v.row.ID, Evidence: ev.ID, Digest: ev.Digest,
		SourceDay: day, LastDay: v.cut.LastDay.Format(time.DateOnly)}
}

// replacementPayload 独立复制变动的日期，交接内容、人员、雇佣及来源原样保留。
func (v *replacementCheck) replacementPayload(owner string, link *replacementLink) (entryPayload, error) {
	p := v.body.entryPayload
	p.Owner, p.Replacement = owner, link
	term := *p.Term
	term.Last, term.Day = link.LastDay, v.cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
	p.Term = &term
	p.Data = proto.CloneOf(p.Data)
	p.Data.ArrivalDate = &term.Day
	// 即使没有改期，当前待撤授权也可能自然到期。重读原件并核实实际清单。
	current := *v.approvalTicket
	current.body.entryPayload = p
	termChange, err := current.loadTerm()
	if err != nil {
		return entryPayload{}, err
	}
	p.Digest = termChange.digest
	return p, nil
}

// readTermOrigin 离职替代以受控原件核对所有内容，改期日期只服从该次锁内冻结的有效截止。
func (t *approvalTicket) readTermOrigin(q perstore.Lookup) (perstore.TermProof, *ent.HcmPerPolicy, error) {
	link := t.body.Replacement
	if link == nil {
		return q.TermOrigin(t.ctx, t.Tx.Client(), t.body.Term.Axis)
	}
	return t.replacementOrigin(q, link)
}

// replacementOrigin 改期核准依据与恢复的原交接分别查证。
func (t *approvalTicket) replacementOrigin(q perstore.Lookup, link *replacementLink) (perstore.TermProof, *ent.HcmPerPolicy, error) {
	day, err := time.Parse(time.DateOnly, link.SourceDay)
	if err != nil || t.body.Term.Axis != "EXIT" || link.LastDay != q.Day.AddDate(0, 0, -1).Format(time.DateOnly) {
		return perstore.TermProof{}, nil, ErrConflict
	}
	source := q
	source.Day = day
	// 更正恢复单的受理键并非首次核准来源键，须追溯原交接修订。
	if t.body.ExitItemsFrom != 0 {
		source, err = t.firstExitSource(q)
		if err != nil {
			return perstore.TermProof{}, nil, err
		}
	}
	p, row, err := source.TermOrigin(t.ctx, t.Tx.Client(), "EXIT")
	if err == nil {
		p.Day, p.Last = q.Day.Format(time.DateOnly), link.LastDay
	}
	return p, row, err
}

// replacementReceipt 改期后核实和送审均展示本次签署的实际截止，不改旧修订载荷。
func (v *replacementCheck) replacementReceipt(out *api.PersonnelApprovalReceipt) *api.PersonnelApprovalReceipt {
	current := exitReview{cut: v.cut}
	current.exitReceipt(out)
	if out.Data != nil {
		out.Data.ArrivalDate = &out.EffectiveOn
	}
	return out
}

// firstExitSource 首次确认可能已改期或替代，只取原始批准来源，当前日期仍由安排决定。
func (t *approvalTicket) firstExitSource(q perstore.Lookup) (perstore.Lookup, error) {
	row, err := t.Tx.HcmRevision.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.FormKey("exit"), r.ApprovalState("APPROVED"), r.ID(t.body.ExitItemsFrom)).Only(t.ctx)
	if err != nil {
		return q, err
	}
	first := &approvalTicket{ticket: t.ticket}
	if json.Unmarshal(row.Payload, &first.body) != nil || first.body.Term == nil || first.body.Data == nil || first.body.Store != q.Store {
		return q, ErrConflict
	}
	// 更正只改日期，不能替换员工、工作或核准清单。
	p := *first.body.Term
	p.Day, p.Last = t.body.Term.Day, t.body.Term.Last
	if orgDigest(p) != orgDigest(*t.body.Term) {
		return q, ErrConflict
	}
	source, err := first.termLookup()
	if link := first.body.Replacement; err == nil && link != nil {
		source.Day, err = time.Parse(time.DateOnly, link.SourceDay)
	}
	return source, err
}
