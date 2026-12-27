// 在途更正按原凭据追加，已确认后也要依次复核本日历版未答复的请求。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ParkDeliveryChange 有新更正但原指令尚未核清时，单独提交待核依据。
func ParkDeliveryChange(ctx context.Context, tx *ent.Tx, q FollowupRequest) error {
	if !q.valid() || q.Change == nil || !q.Change.valid(q) || q.Resume {
		return roles.ErrInvalid
	}
	days, err := q.Source.Days(q.Period, q.Zone)
	if err != nil || len(days) != 1 {
		return roles.ErrInvalid
	}
	id := DeliveryID{Tenant: q.Source.TenantID, Book: q.BookID, Followup: q.Change.Prior}
	d, err := id.lock(ctx, tx)
	if err != nil {
		return err
	}
	// 只在同日同一未核清前件上挂起，不能借待核变更原件。
	if !d.canPark(q, days[0]) {
		return roles.ErrConflict
	}
	return d.parkOnce(ctx, tx, q)
}

// parkOnce 持有当前原件锁后查同日所有前件，已经办成的更正不能移到另一版待核。
func (d lockedDelivery) parkOnce(ctx context.Context, tx *ent.Tx, q FollowupRequest) error {
	rows, err := followupDayRows(tx, d.item).Select(hcmperfollowup.FieldID, hcmperfollowup.FieldCorrectionKey).All(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, f := range rows {
		if f.CorrectionKey != nil && *f.CorrectionKey == q.Change.Key {
			return roles.ErrConflict
		}
		ids = append(ids, f.ID)
	}
	return d.recordPending(ctx, tx, q, ids)
}

// recordPending 已在前版挂起的同义请求只回读，不再排队或改变原始经办记录。
func (d lockedDelivery) recordPending(ctx context.Context, tx *ent.Tx, q FollowupRequest, ids []int64) error {
	f := d.item
	prev, err := tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(f.TenantID), hcmperevidence.BookID(f.BookID),
		hcmperevidence.FollowupIDIn(ids...), hcmperevidence.ProofKind("PENDING_CHANGE"), hcmperevidence.ProofKey(q.Change.Key)).Only(ctx)
	day := perstore.FollowupDay{Item: f.ItemKey, Period: followupPeriod(f)}
	if ent.IsNotFound(err) {
		return d.parked(q, day).record(ctx, tx)
	}
	if err != nil {
		return err
	}
	return q.matchPending(prev, day)
}

// parked 冻结拟更正日、受理时刻和理由，待前件核清后复核。
func (d lockedDelivery) parked(q FollowupRequest, day perstore.FollowupDay) dailyProof {
	return dailyProof{item: d.item, actor: q.Actor, kind: "PENDING_CHANGE", key: q.Change.Key,
		basis: map[string]any{"change": q.Change, "period": day.Period, "item": day.Item,
			"reason": q.Proof, "owner": q.OwnerMember, "at": q.At.UTC(), "target": q.Target}}
}

// canPark 所属版本、工作与原指令应一致，受理待回也须继续挂起。
func (d lockedDelivery) canPark(q FollowupRequest, day perstore.FollowupDay) bool {
	f := d.item
	if f.SupersededAt != nil || !q.belongs(f) || q.Change.Edition != f.Edition || q.Change.Version != f.Version {
		return false
	}
	if f.ItemKey != day.Item || followupPeriod(f) != day.Period || d.line.Target != q.Target {
		return false
	}
	return d.row.State != "SUCCESS" || f.Status == "ACCEPTED"
}

// followupDayRows 暂挂和办结均按同一明细及当地日期取全部历史版。
func followupDayRows(tx *ent.Tx, f *ent.HcmPerFollowup) *ent.HcmPerFollowupQuery {
	query := tx.HcmPerFollowup.Query().Where(hcmperfollowup.TenantID(f.TenantID), hcmperfollowup.BookID(f.BookID), hcmperfollowup.ItemKey(f.ItemKey))
	if f.FromDay == nil {
		query.Where(hcmperfollowup.FromDayIsNil())
	} else {
		query.Where(hcmperfollowup.FromDay(*f.FromDay))
	}
	return query
}

// pendingForDay 取出同日尚未答复的第一条待核请求。
func pendingForDay(ctx context.Context, tx *ent.Tx, f *ent.HcmPerFollowup) (*ent.HcmPerEvidence, error) {
	ids, err := followupDayRows(tx, f).IDs(ctx)
	if err != nil {
		return nil, err
	}
	// 证据按企业锁内编号稳定排序，结论的 reply_to 对应原待核。
	rows, err := tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(f.TenantID), hcmperevidence.BookID(f.BookID),
		hcmperevidence.FollowupIDIn(ids...), hcmperevidence.Or(hcmperevidence.ProofKind("PENDING_CHANGE"), hcmperevidence.ReplyToNotNil())).
		Order(ent.Asc(hcmperevidence.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	return firstPending(rows), nil
}

// firstPending 带答复的待核不再挡住后续请求。
func firstPending(rows []*ent.HcmPerEvidence) *ent.HcmPerEvidence {
	answered := make(map[int64]bool)
	for _, row := range rows {
		if row.ReplyTo != nil {
			answered[*row.ReplyTo] = true
		}
	}
	for _, row := range rows {
		if row.ProofKind != nil && *row.ProofKind == "PENDING_CHANGE" && !answered[row.ID] {
			return row
		}
	}
	return nil
}

// saveInOrder 已核准新差额仅能依次处理原待核件，前件仍按当前实际版重验。
func (b followupBatch) saveInOrder(ctx context.Context, tx *ent.Tx) ([]int64, error) {
	q := b.request
	if q.Change == nil || len(b.fresh) == 0 || b.fresh[0].prior == nil {
		return b.save(ctx, tx)
	}
	pending, err := pendingForDay(ctx, tx, b.fresh[0].prior)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return b.save(ctx, tx)
	}
	return b.resolve(ctx, tx, pending)
}

// resolve 同一明细上有更早未解决请求时，保留原待核且不发指令。
func (b followupBatch) resolve(ctx context.Context, tx *ent.Tx, pending *ent.HcmPerEvidence) ([]int64, error) {
	q := b.request
	if err := q.matchPending(pending, b.fresh[0].day); err != nil {
		return nil, err
	}
	ids, err := b.save(ctx, tx)
	if err != nil {
		return nil, err
	}
	return ids, b.reply(ctx, tx, pending)
}

// matchPending 按原证据核对业务内容。办理人、核实时刻及前件版本随接续更新。
func (q FollowupRequest) matchPending(p *ent.HcmPerEvidence, day perstore.FollowupDay) error {
	var v struct {
		Change FollowupChange `json:"change"` // 登记时的差异及原单发依据
		Item   string         `json:"item"`   // 稳定来源
		Period string         `json:"period"` // 当地日期
		Reason string         `json:"reason"` // 原核准原因
		Target string         `json:"target"` // 接收方
		Owner  int64          `json:"owner"`  // 交接责任人
	}
	if p.ProofKey == nil || *p.ProofKey != q.Change.Key || json.Unmarshal(p.Basis, &v) != nil {
		return roles.ErrConflict
	}
	// 禁止将同一凭据换作另一笔差额或改变交接对象。
	if v.Change.Key != q.Change.Key || v.Change.Difference != q.Change.Difference || v.Change.PaidBasis != q.Change.PaidBasis ||
		v.Item != day.Item || v.Period != day.Period || v.Reason != q.Proof || v.Target != q.Target || v.Owner != q.OwnerMember {
		return roles.ErrConflict
	}
	return nil
}

// reply 与新版本同一事务追加办理结论，不修改原请求。
func (b followupBatch) reply(ctx context.Context, tx *ent.Tx, pending *ent.HcmPerEvidence) error {
	q, f := b.request, b.fresh[0]
	p := dailyProof{item: f.prior, actor: q.Actor, kind: "CHANGE_REPLY", key: q.Change.Key}
	raw, err := json.Marshal(map[string]any{"resolved": pending.ID, "next": f.id, "change": q.Change, "proof": q.Proof, "at": q.At.UTC()})
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	return p.insert(tx, raw, digest).SetReplyTo(pending.ID).Exec(ctx)
}
