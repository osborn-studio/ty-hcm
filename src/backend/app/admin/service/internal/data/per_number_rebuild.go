// 不逐单查写数据库。先核对全部原始受理，再批量补入旧单并分状态换代。
package data

import (
	"context"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// rebuild 同一修订不能在结果未知或用毕、已退后复活。
func (p *numberRebuild) rebuild(ctx context.Context, tx *ent.Tx) error {
	s := p.series
	rows, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(s.TenantID),
		hcmpernumberhold.SeriesID(s.ID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 比对原受理证据后才允许批写。
	batch, err := p.compare(rows, tx)
	if err != nil {
		return err
	}
	if err = p.writeBatch(ctx, tx, batch); err != nil {
		return err
	}
	return p.readBack(ctx, tx)
}

// numberBatch 将原有行按最终状态分组，缺失行保留原时刻和原受理序。
type numberBatch struct {
	existing map[string][]predicate.HcmPerNumberHold // 每组核对原行版本
	missing  []*ent.HcmPerNumberHoldCreate           // 仅服务端查到且库中未留数的原单
}

// index 按受理证据建立待核清单，禁止倒填未来时刻。
func (p *numberRebuild) index() (map[int64]perstore.NumberCandidate, map[string]int64, error) {
	pending := make(map[int64]perstore.NumberCandidate)
	byNo := make(map[string]int64)
	for _, r := range p.Rows {
		if r.Seq > math.MaxInt32 || r.At.After(p.Approval.CheckedAt) {
			return nil, nil, perstore.ErrSeriesChanged
		}
		pending[r.Revision], byNo[r.AcceptNo] = r, r.Revision
		p.lastSeq = max(p.lastSeq, int32(r.Seq))
	}
	return pending, byNo, nil
}

// compare 已结束的受理号不能给另一修订使用，所有未结束预留必须有明确处置。
func (p *numberRebuild) compare(rows []*ent.HcmPerNumberHold, tx *ent.Tx) (numberBatch, error) {
	pending, byNo, err := p.index()
	if err != nil {
		return numberBatch{}, err
	}
	b := numberBatch{existing: make(map[string][]predicate.HcmPerNumberHold)}
	// 已有受理记录全部逐字段比对后，才能填补缺口。
	for _, h := range rows {
		if err := p.match(h, pending, byNo, &b); err != nil {
			return b, err
		}
	}
	if err := checkLegacyOrder(rows, pending); err != nil {
		return b, err
	}
	for _, r := range pending {
		b.missing = append(b.missing, p.createLegacy(tx, r))
	}
	return b, nil
}

// match 锁后比对原送审身份，已结束或不同受理序一律拒绝。
func (p *numberRebuild) match(h *ent.HcmPerNumberHold, pending map[int64]perstore.NumberCandidate, byNo map[string]int64, b *numberBatch) error {
	r, found := pending[h.RevisionID]
	if h.EndedAt != nil {
		if found || byNo[h.AcceptNo] != 0 {
			return perstore.ErrSeriesChanged
		}
		return nil
	}
	if !found || h.OwnerID != nil || h.Generation > p.Generation || h.State != "RESERVED" && h.State != "WAITING" {
		return perstore.ErrSeriesChanged
	}
	// PostgreSQL 时刻精度为微秒，复核以原受理证据为准。
	if h.CaseID != r.CaseID || h.AcceptSeq != r.Seq || h.AcceptNo != r.AcceptNo || !h.AcceptedAt.Equal(r.At.Truncate(time.Microsecond)) {
		return perstore.ErrSeriesChanged
	}
	state := p.holdState(r.Revision)
	b.existing[state] = append(b.existing[state], hcmpernumberhold.And(hcmpernumberhold.ID(h.ID), hcmpernumberhold.Version(h.Version)))
	delete(pending, r.Revision)
	return nil
}

// holdState 受阻只意味着无资格发号，原单终止前保留等待记录。
func (p *numberRebuild) holdState(revision int64) string {
	switch action := p.queue.Results[revision]; action {
	case "REUSE":
		return "RETURNED"
	case "BLOCKED":
		return "WAITING"
	default:
		return action
	}
}

// createLegacy 缺失旧单按原修订一次补齐，再次送审必须使用新修订。
func (p *numberRebuild) createLegacy(tx *ent.Tx, r perstore.NumberCandidate) *ent.HcmPerNumberHoldCreate {
	s, state := p.series, p.holdState(r.Revision)
	create := tx.HcmPerNumberHold.Create().SetTenantID(s.TenantID).SetSeriesID(s.ID).SetCaseID(r.CaseID).
		SetRevisionID(r.Revision).SetAcceptNo(r.AcceptNo).SetAcceptedAt(r.At).SetAcceptSeq(r.Seq).SetGeneration(p.Generation).SetState(state)
	if state == "RETURNED" {
		create.SetEndedAt(p.Approval.CheckedAt)
	}
	return create
}

// writeBatch 同一事务分别更新、补入，保存原始受理顺序。
func (p *numberRebuild) writeBatch(ctx context.Context, tx *ent.Tx, b numberBatch) error {
	if err := p.apply(ctx, tx, "RETURNED", b.existing["RETURNED"]); err != nil {
		return err
	}
	if err := p.apply(ctx, tx, "WAITING", b.existing["WAITING"]); err != nil {
		return err
	}
	if err := p.apply(ctx, tx, "RESERVED", b.existing["RESERVED"]); err != nil {
		return err
	}
	// 最后补历史缺行，保证新旧记录共用同一代次。
	if len(b.missing) == 0 {
		return nil
	}
	return tx.HcmPerNumberHold.CreateBulk(b.missing...).Exec(ctx)
}

// apply 更新计数不足必须整体回滚。
func (p *numberRebuild) apply(ctx context.Context, tx *ent.Tx, state string, rows []predicate.HcmPerNumberHold) error {
	if len(rows) == 0 {
		return nil
	}
	update := tx.HcmPerNumberHold.Update().Where(hcmpernumberhold.TenantID(p.series.TenantID), hcmpernumberhold.SeriesID(p.series.ID),
		hcmpernumberhold.EndedAtIsNil(), hcmpernumberhold.Or(rows...)).SetGeneration(p.Generation).SetState(state).AddVersion(1)
	// 仅退还结束有效期，等候与预留继续保留原受理。
	if state == "RETURNED" {
		update.SetEndedAt(p.Approval.CheckedAt)
	}
	// 更新行数与锁定行数须完全一致。
	n, err := update.Save(ctx)
	if err != nil {
		return err
	}
	if n != len(rows) {
		return perstore.ErrSeriesChanged
	}
	return nil
}

// readBack 逐单核实当前有效行和预期总数，禁止漏单、重留或跨代遗留。
func (p *numberRebuild) readBack(ctx context.Context, tx *ent.Tx) error {
	live, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(p.series.TenantID),
		hcmpernumberhold.SeriesID(p.series.ID), hcmpernumberhold.EndedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	if len(live) != p.liveCount() {
		return perstore.ErrSeriesChanged
	}
	// 总数相同仍需防范不同修订互换资格。
	for _, h := range live {
		if h.Generation != p.Generation || h.State != p.holdState(h.RevisionID) || h.OwnerID != nil {
			return perstore.ErrSeriesChanged
		}
	}
	return nil
}

// liveCount 沿用和未批超额退还结束，受阻的原单保留等待记录。
func (p *numberRebuild) liveCount() int {
	want := 0
	for rev := range p.queue.Results {
		if p.holdState(rev) != "RETURNED" {
			want++
		}
	}
	return want
}
