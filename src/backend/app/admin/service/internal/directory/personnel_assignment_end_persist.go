// 提前结束只改目标段与实占，保留自然止日、工作和其他任职。
package directory

import (
	"sort"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
)

// endSeatKey 按名额与份额定位本段唯一实占片。
type endSeatKey struct {
	quota string // 名额键
	slice int32  // 份额序号
}

// endSeatRelease 同一释放日的实占片一次批量更新。
type endSeatRelease struct {
	from time.Time         // 新释放起日
	rows []*ent.HcmPerSeat // 待释放的实占片
}

// persistEnd 生效时改写目标段、关闭依据并按计划退回实占。
func (v *termChange) persistEnd(log *changeBatch) error {
	plan := v.end.plan
	// 只有规则层明确允许生效时才改段、关依据并退额。
	if plan.Action != "APPLY" || plan.Period.Until == "" {
		return ErrConflict
	}
	end, err := time.Parse(time.DateOnly, plan.Period.Until)
	if err != nil {
		return ErrConflict
	}
	if err = v.closeEndSegment(end, log); err != nil {
		return err
	}
	// 依据按新终点关闭，再退该段尚未替代的实际占用。
	if err = v.closeEndBasis(end, log); err != nil {
		return err
	}
	if err = v.releaseEndSeats(end, log); err != nil {
		return err
	}
	// 段、依据、实占和审计变化随同一执行回执原子提交。
	return v.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(v.ctx)
}

// closeEndSegment 以原版本条件把自然止日提前到所选末日次日。
func (v *termChange) closeEndSegment(end time.Time, log *changeBatch) error {
	s := v.segment
	where := originalEnd(s.ValidUntil, hcmpersegment.ValidUntilIsNil, hcmpersegment.ValidUntil)
	err := v.Tx.HcmPerSegment.UpdateOne(s).Where(hcmpersegment.Version(s.Version), where).
		SetValidUntil(end).AddVersion(1).SetUpdatedAt(v.Now).Exec(v.ctx)
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	log.closeRow("SEGMENT", s.ID, s.Version)
	return nil
}

// closeEndBasis 原依据止于新的段终点，批量更新并保留数据库原始错误。
func (v *termChange) closeEndBasis(end time.Time, log *changeBatch) error {
	rows, err := v.endBasisRows(end)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	// 同段原依据一次条件更新，数量不符才按业务冲突处理。
	n, err := v.Tx.HcmPerBasis.Update().Where(hcmperbasis.TenantID(v.q.Tenant), hcmperbasis.IDIn(ids...), hcmperbasis.ReplacedByIsNil()).
		SetValidUntil(end).Save(v.ctx)
	if err = exitCount(n, ids, err); err != nil {
		return err
	}
	for _, row := range rows {
		log.closeRow("BASIS", row.ID, 1)
	}
	return nil
}

// endBasisRows 读取仍覆盖新终点之后的原依据。
func (v *termChange) endBasisRows(end time.Time) ([]*ent.HcmPerBasis, error) {
	return v.Tx.HcmPerBasis.Query().Where(hcmperbasis.TenantID(v.q.Tenant), hcmperbasis.SegmentID(v.segment.ID),
		hcmperbasis.ReplacedByIsNil(), hcmperbasis.Or(hcmperbasis.ValidUntilIsNil(), hcmperbasis.ValidUntilGT(end))).All(v.ctx)
}

// releaseEndSeats 只按计划退回实占，一次查询本段实占并按释放日批量更新。
func (v *termChange) releaseEndSeats(_ time.Time, log *changeBatch) error {
	if len(v.end.plan.Release) == 0 {
		return nil
	}
	// 本次实占片一次读取，不在计划循环中逐片查库。
	groups, err := v.endSeatGroups()
	if err != nil {
		return err
	}
	// 释放日排序后逐组批量更新，同组内不再逐片查库。
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err = v.releaseEndSeatGroup(groups[key], log); err != nil {
			return err
		}
	}
	return nil
}

// endSeatRows 一次读取本段当前实占并按名额与份额索引。
func (v *termChange) endSeatRows() (map[endSeatKey]*ent.HcmPerSeat, error) {
	rows, err := v.Tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(v.q.Tenant), hcmperseat.SegmentID(v.segment.ID),
		hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).All(v.ctx)
	if err != nil {
		return nil, err
	}
	byKey := map[endSeatKey]*ent.HcmPerSeat{}
	for _, row := range rows {
		byKey[endSeatKey{quota: row.QuotaKey, slice: row.SliceNo}] = row
	}
	return byKey, nil
}

// endSeatGroups 按实占片定位计划中的释放日期并分组。
func (v *termChange) endSeatGroups() (map[string]*endSeatRelease, error) {
	byKey, err := v.endSeatRows()
	if err != nil {
		return nil, err
	}
	groups := map[string]*endSeatRelease{}
	for _, part := range v.end.plan.Release {
		if err = endSeatAdd(groups, byKey, part); err != nil {
			return nil, err
		}
	}
	return groups, nil
}

// endSeatAdd 每片计划必须解析释放日并找到对应未释放实占片。
func endSeatAdd(groups map[string]*endSeatRelease, byKey map[endSeatKey]*ent.HcmPerSeat, part per.SeatPart) error {
	// 释放日必须可解析且对应本段未释放实占片。
	from, err := time.Parse(time.DateOnly, part.Period.From)
	if err != nil {
		return ErrConflict
	}
	row, ok := byKey[endSeatKey{quota: part.Quota, slice: part.Unit}]
	if !ok {
		return ErrConflict
	}
	// 同一释放日的实占片合并为一次条件更新。
	group := groups[part.Period.From]
	if group == nil {
		group = &endSeatRelease{from: from}
		groups[part.Period.From] = group
	}
	group.rows = append(group.rows, row)
	return nil
}

// releaseEndSeatGroup 同释放日实占片一次更新，数据库错误原样返回。
func (v *termChange) releaseEndSeatGroup(group *endSeatRelease, log *changeBatch) error {
	// 原编号与版本作为批量条件，任何一片变化都不放过。
	ids := make([]int64, 0, len(group.rows))
	preds := make([]predicate.HcmPerSeat, 0, len(group.rows))
	for _, row := range group.rows {
		ids = append(ids, row.ID)
		preds = append(preds, hcmperseat.And(hcmperseat.ID(row.ID), hcmperseat.Version(row.Version)))
	}
	// 数据库更新错误原样返回，数量不符才按业务冲突处理。
	n, err := v.Tx.HcmPerSeat.Update().Where(hcmperseat.TenantID(v.q.Tenant), hcmperseat.SegmentID(v.segment.ID), hcmperseat.Or(preds...),
		hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).SetState("RELEASED").SetValidUntil(group.from).SetReleasedAt(v.Now).
		SetReleaseRef(v.revisionRef()).AddVersion(1).SetUpdatedAt(v.Now).Save(v.ctx)
	if err = exitCount(n, ids, err); err != nil {
		return err
	}
	// 成功后记录全部释放片版本变化。
	for _, row := range group.rows {
		log.closeRow("SEAT", row.ID, row.Version)
	}
	return nil
}
