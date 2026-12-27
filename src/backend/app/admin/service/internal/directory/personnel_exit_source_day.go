// 离职改期只改变实际最后工作日，原核准件另按当时的业务日期读取。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
	if p.Term.Day == v.body.Term.Day {
		return p, nil
	}
	// 改期后的期间、编制和交接依据按现行日重新核准，原修订的摘要不动。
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
	source := q
	var err error
	source.Day, err = time.Parse(time.DateOnly, link.SourceDay)
	if err != nil || t.body.Term.Axis != "EXIT" || link.LastDay != q.Day.AddDate(0, 0, -1).Format(time.DateOnly) {
		return perstore.TermProof{}, nil, ErrConflict
	}
	// 保留政策编号、原批准版本及内容核对，后续锁期和工作验证使用实际日期。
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
