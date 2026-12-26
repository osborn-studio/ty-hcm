// 退审只归还本修订仍持有的额外预留。仅供已核准本次退回或撤回的原单事务调用。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/flow"
)

// DocketRelease 由事务内已锁定的原修订和本次审批证明构造，外部参数不可指定要释放的席位。
type DocketRelease struct {
	Revision *ent.HcmRevision // 只操作这份真实修订。
	At       time.Time        // 服务器时刻。
	Proof    string           // 决定依据。
}

// Release 锁定同一修订的所有片，保留已释放的历史。遇到实占或不一致直接拒绝。
func (q DocketRelease) Release(ctx context.Context, tx *ent.Tx) error {
	r := q.Revision
	if tx == nil || !draftStored(r) || q.At.IsZero() || len(q.Proof) != 64 {
		return flow.ErrInvalid
	}
	rows, err := tx.HcmPerSeat.Query().Where(s.TenantID(r.TenantID), s.OriginBookID(r.BookID), s.RevisionID(r.ID),
		s.SupersededByIsNil(), s.StateNEQ("RELEASED")).Order(ent.Asc(s.FieldSegmentNo, s.FieldSliceNo, s.FieldID)).ForUpdate().All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	keys := make([]predicate.HcmPerSeat, 0, len(rows))
	// 从锁内结果生成四列业务键及版本，不以一个段的一条预留代替整份申请。
	for _, row := range rows {
		if row.State != "HELD" || row.SegmentID != nil || row.SliceNo <= 0 {
			return flow.ErrConflict
		}
		keys = append(keys, s.And(s.ID(row.ID), s.Version(row.Version), s.SegmentNo(row.SegmentNo), s.SliceNo(row.SliceNo)))
	}
	return q.releaseKeys(ctx, tx, keys)
}

// releaseKeys 只更新锁内核对过的同版未转实片。
func (q DocketRelease) releaseKeys(ctx context.Context, tx *ent.Tx, keys []predicate.HcmPerSeat) error {
	r := q.Revision
	n, err := tx.HcmPerSeat.Update().Where(s.TenantID(r.TenantID), s.OriginBookID(r.BookID), s.RevisionID(r.ID),
		s.State("HELD"), s.SegmentIDIsNil(), s.SupersededByIsNil(), s.Or(keys...)).SetState("RELEASED").SetReleaseRef(q.Proof).
		SetReleasedAt(q.At).SetUpdatedAt(q.At).AddVersion(1).Save(ctx)
	if err == nil && n != len(keys) {
		return flow.ErrConflict
	}
	return err
}
