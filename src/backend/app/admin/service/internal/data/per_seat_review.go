// 旧批准件只能使用原单位。核准名册启用后只接受新单位，不推定旧键和新序号的对应关系。
package data

import (
	"context"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// fixedLimit 兼容件只授予一个明确的原单位，没有从该单位扩展出的可选容量。
func (q *SeatOrder) fixedLimit() ([]per.SeatLimit, error) {
	if len(q.Jobs) != 1 || len(q.Carry) > 0 || q.Number != nil {
		return nil, orgfacts.ErrConflict
	}
	j, a := q.Jobs[0], q.Original
	if a.OriginalUnit() == "" || a.Quota != j.Need.Quota || a.Segment != j.Need.Job || a.Company != j.Company || a.Share != j.Share || a.Amount != j.Need.FTE || a.Arrival != j.Need.Period.From {
		return nil, orgfacts.ErrConflict
	}
	q.fixed = a.OriginalUnit()
	return []per.SeatLimit{{Quota: j.Need.Quota, Period: j.Need.Period, Limit: 1, Version: q.Document.RevisionID}}, nil
}

// unitNumber 固定单位是独立的原件，其余只能是从一开始的规范十进制编号。
func (q SeatOrder) unitNumber(key string) (int32, bool) {
	if q.fixed != "" {
		return 1, key == q.fixed
	}
	n, err := strconv.ParseInt(key, 10, 32)
	return int32(n), err == nil && n > 0 && strconv.FormatInt(n, 10) == key
}

// unitKey 只在整单核对通过后将同一批准件的原键原样保存。
func (q SeatOrder) unitKey(n int32) string {
	if q.fixed != "" {
		return q.fixed
	}
	return strconv.FormatInt(int64(n), 10)
}

// ReviewSeats 到岗前在已锁定的企业内试算，禁止预览时新增占用或局部补缺。
func (q SeatOrder) ReviewSeats(ctx context.Context, tx *ent.Tx, held bool) error {
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = q.Document.lock(ctx, tx); err != nil {
		return err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return err
	}
	// 应预占的必须全部存在，免预占原单不能被其他事务补记。
	delta, err := q.plan(ledger, limits)
	if err != nil {
		return err
	}
	if held != (len(ledger.repeated) > 0) || held && len(delta.Add) > 0 || len(delta.Release) > 0 {
		return orgfacts.ErrConflict
	}
	return nil
}

// Reserved 按稳定段号返回所有未转实片供变更记录留存前像。
func (d SeatDocument) Reserved(ctx context.Context, tx *ent.Tx, segment string) ([]*ent.HcmPerSeat, error) {
	return tx.HcmPerSeat.Query().Where(s.TenantID(d.TenantID), s.OriginBookID(d.BookID), s.RevisionID(d.RevisionID), s.SegmentNo(segment),
		s.SupersededByIsNil(), s.State("HELD"), s.SegmentIDIsNil()).Order(ent.Asc(s.FieldID)).ForUpdate().All(ctx)
}
