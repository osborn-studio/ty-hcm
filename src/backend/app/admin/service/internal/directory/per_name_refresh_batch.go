// 企业锁内批量预载在办修订、有效核对行和冻结证据，再按修订原单比较。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// nameBatch 仅保留本次预载的原单状态，不跨事务复用。
type nameBatch struct {
	state map[int64]string                 // 修订审批状态
	rows  map[int64][]*ent.HcmPerReview    // 每个修订有效组
	sets  map[[2]int64]*ent.HcmPerEvidence // 修订和组代对应的冻结记录
}

// nameChange 已核准的原单和本次要派发的候选清单。
type nameChange struct {
	docket *ent.HcmPerDocket // 锁内原单
	state  nameRefreshState  // 最新候选和原核对行
}

// loadNameBatch 同企业原单按修订批量取数，锁定核对行时按主键顺序。
func (in nameRefreshInput) loadNameBatch(docs []*ent.HcmPerDocket) (nameBatch, error) {
	b := nameBatch{state: map[int64]string{}, rows: map[int64][]*ent.HcmPerReview{}, sets: map[[2]int64]*ent.HcmPerEvidence{}}
	if len(docs) == 0 {
		return b, nil
	}
	ids := make([]int64, 0, len(docs))
	for _, v := range docs {
		ids = append(ids, v.RevisionID)
	}
	// 先取得审批状态，避免已完成的原单重新派发。
	t := in.ticket
	revisions, err := t.Tx.HcmRevision.Query().Where(rev.TenantID(t.row.TenantID), rev.IDIn(ids...)).Select(rev.FieldID, rev.FieldApprovalState).All(t.ctx)
	if err != nil {
		return b, err
	}
	for _, v := range revisions {
		b.state[v.ID] = v.ApprovalState
	}
	return b, b.loadReviews(t, ids)
}

// loadReviews 已失效行只作追溯，不再参与当代比较。
func (b nameBatch) loadReviews(t *approvalTicket, ids []int64) error {
	rows, err := t.Tx.HcmPerReview.Query().Where(r.TenantID(t.row.TenantID), r.RevisionIDIn(ids...), r.Kind("NAME"), r.StateNEQ("INVALID")).Order(r.ByID()).ForUpdate().All(t.ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		b.rows[v.RevisionID] = append(b.rows[v.RevisionID], v)
	}
	return b.evidence(t, ids)
}

// evidence 无候选同样有本代冻结凭据，未完成提交的表单不参与刷新。
func (b nameBatch) evidence(t *approvalTicket, ids []int64) error {
	rows, err := t.Tx.HcmPerEvidence.Query().Where(ev.TenantID(t.row.TenantID), ev.RevisionIDIn(ids...), ev.EventKey("NAME_SET")).Select(ev.FieldEdition, ev.FieldRevisionID, ev.FieldBasis, ev.FieldDigest, ev.FieldBookID).All(t.ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		b.sets[[2]int64{v.RevisionID, v.Edition}] = v
	}
	return nil
}

// eligible 只处理已提交查重且仍在原办理步骤的入职原单。
func (b nameBatch) eligible(docs []*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error) {
	var out []*ent.HcmPerDocket
	for _, d := range docs {
		id := d.RevisionID
		if b.state[id] == "" {
			return nil, ErrConflict
		}
		if !nameRefreshStage(b.state[id], d.Stage) {
			continue
		}
		if len(b.rows[id]) == 0 && b.sets[[2]int64{id, d.MatchEpoch}] == nil {
			continue
		}
		// 不允许把旧组代或其他账套的行混入本次重派。
		for _, row := range b.rows[id] {
			if row.BookID != d.BookID || row.MatchEpoch == nil || *row.MatchEpoch != d.MatchEpoch {
				return nil, ErrConflict
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// changes 所有来源、归并链、候选、用途及工作只装载一次，在内存判定受影响的单据。
func (b nameBatch) changes(in nameRefreshInput, docs []*ent.HcmPerDocket) ([]nameChange, error) {
	live, err := b.eligible(docs)
	if err != nil {
		return nil, err
	}
	sets, err := in.store.EntryRefreshSets(in.ticket.ctx, in.ticket.Tx, live, in.at)
	if err != nil {
		return nil, err
	}
	return b.compare(live, sets)
}

// compare 已装入的组按原单检查，避免无关原单进入写入流程。
func (b nameBatch) compare(live []*ent.HcmPerDocket, sets map[int64]perstore.CandidateSet) ([]nameChange, error) {
	var out []nameChange
	for _, d := range live {
		rows := b.rows[d.RevisionID]
		st := markNameRefresh(nameRefreshState{set: sets[d.ID], rows: rows}, rows)
		// 唯一证件归属不派人工行，须从本代冻结证据区分已核实无人和唯一命中。
		if len(rows) == 0 {
			ev := b.sets[[2]int64{d.RevisionID, d.MatchEpoch}]
			var err error
			st.changed, err = perstore.UnassignedChanged(ev, st.set, data.NameOutcome(st.set.Rows))
			if err != nil {
				return nil, err
			}
		}
		if st.changed {
			out = append(out, nameChange{d, st})
		}
	}
	return out, nil
}
