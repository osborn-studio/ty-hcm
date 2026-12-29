// 席位账按稳定单位从锁内事实还原，新增只写差额，不修改历史起日。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// seatLedger 现行占用包括已释放但仍有历史实占的行。
type seatLedger struct {
	held     []per.SeatPart // 仍在审批预留的切片
	parts    []per.SeatPart // 有效切片
	repeated []per.SeatPart // 本修订已登记切片
}

// reserveSeats 先重算旧事实和本次重放，再一次写入新增。
func (q SeatOrder) reserveSeats(ctx context.Context, tx *ent.Tx, limits []per.SeatLimit) (per.SeatDelta, error) {
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return per.SeatDelta{}, err
	}
	delta, err := q.plan(ledger, limits)
	if err != nil {
		return per.SeatDelta{}, err
	}
	return delta, q.saveSeats(ctx, tx, delta.Add)
}

// plan 送审落库和到岗试算必须针对同一份锁内原账。
func (q SeatOrder) plan(ledger seatLedger, limits []per.SeatLimit) (per.SeatDelta, error) {
	needs := make([]per.SeatNeed, 0, len(q.Jobs))
	for _, job := range q.Jobs {
		needs = append(needs, job.Need)
	}
	delta, err := per.PlanSeats(needs, limits, ledger.parts)
	if err != nil {
		return per.SeatDelta{}, err
	}
	// 原修订只允许原样重放，不能借重试改期。
	if len(ledger.repeated) > 0 && (len(delta.Add) > 0 || ledger.changed(delta.Release)) {
		return per.SeatDelta{}, orgfacts.ErrConflict
	}
	return delta, nil
}

// changed 本次原片不应因重放被纳入待释放范围。
func (l seatLedger) changed(retired []per.SeatPart) bool {
	for _, r := range retired {
		for _, old := range l.repeated {
			if r.Job == old.Job && r.Quota == old.Quota && seatCovers(old.Period, r.Period) {
				return true
			}
		}
	}
	return false
}

// ledger 批量锁同岗、同段和本修订全部行，退过的原修订不可复活。
func (q SeatOrder) ledger(ctx context.Context, tx *ent.Tx) (seatLedger, error) {
	var jobs, quotas []string
	for _, j := range q.Jobs {
		jobs = append(jobs, j.Need.Job)
		quotas = append(quotas, j.Need.Quota)
	}
	d := q.Document
	// 其他修订已释放的纯预占不挤占容量，已实占的历史仍需扣减。
	rows, err := tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, hcmperseat.TenantID(d.TenantID), hcmperseat.SupersededByIsNil(),
		hcmperseat.Or(hcmperseat.RevisionID(d.RevisionID), hcmperseat.And(
			hcmperseat.Or(hcmperseat.QuotaKeyIn(quotas...), hcmperseat.SegmentNoIn(jobs...)),
			hcmperseat.Or(hcmperseat.StateIn("HELD", "USED"), hcmperseat.SegmentIDNotNil())))).
		Order(ent.Asc(hcmperseat.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return seatLedger{}, err
	}
	return q.checkedParts(ctx, tx, rows)
}

// checkedParts 旧件只有通过同岗额度及原始单位核对，才可参与公共切片分配。
func (q SeatOrder) checkedParts(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat) (seatLedger, error) {
	if q.fixed == "" {
		scopes := make(map[string]perstore.SeatScope)
		for _, job := range q.Jobs {
			scopes[job.Need.Quota] = perstore.SeatScope{Company: job.Company, Org: job.OrgID}
		}
		units, err := perstore.SeatUnits(ctx, tx, rows, scopes)
		if err != nil {
			return seatLedger{}, err
		}
		q.units = units
	}
	return q.readParts(rows)
}

// readParts 只能沿用已逐项核准的原行和版本，不能仅凭段号相同复用。
func (q SeatOrder) readParts(rows []*ent.HcmPerSeat) (seatLedger, error) {
	carry := make(map[int64]int64)
	for _, r := range q.Carry {
		carry[r.ID] = r.Version
	}
	if len(carry) != len(q.Carry) {
		return seatLedger{}, orgfacts.ErrConflict
	}
	return q.collectParts(rows, carry)
}

// collectParts 查完后仍缺原片时要求重新核实。
func (q SeatOrder) collectParts(rows []*ent.HcmPerSeat, carry map[int64]int64) (seatLedger, error) {
	var l seatLedger
	for _, r := range rows {
		if q.fixed != "" && r.UnitKey != q.fixed && r.RevisionID != q.Document.RevisionID && r.SegmentNo != q.Jobs[0].Need.Job {
			continue
		}
		part, err := q.readPart(r, carry)
		if err != nil {
			return seatLedger{}, err
		}
		// 分列预留与本修订，保留全部有效片供送审。
		l.include(part, r.RevisionID == q.Document.RevisionID, r.State == "HELD")
	}
	if len(carry) != 0 {
		return seatLedger{}, orgfacts.ErrConflict
	}
	return l, nil
}

// include 本修订原片不重复写，预占子集单独供余额展示。
func (l *seatLedger) include(part per.SeatPart, repeated, held bool) {
	if repeated {
		l.repeated = append(l.repeated, part)
	}
	if held {
		l.held = append(l.held, part)
	}
	l.parts = append(l.parts, part)
}

// readPart 仅接受核准的一至上限的规范编号，旧制单位无法对应时先核实。
func (q SeatOrder) readPart(r *ent.HcmPerSeat, carry map[int64]int64) (per.SeatPart, error) {
	n, ok := q.unitNumber(r)
	if !ok {
		return per.SeatPart{}, orgfacts.ErrConflict
	}
	p := per.SeatPart{Job: r.SegmentNo, Quota: r.QuotaKey, Unit: n, Period: seatDates(r.ValidFrom, r.ValidUntil)}
	// 其他来源保留全量占用，不从他单借用同名段。
	if r.RevisionID == q.Document.RevisionID {
		j, ok := q.source(p)
		if !ok || r.State != "HELD" || r.OriginBookID != q.Document.BookID || j.Share != r.ShareKey || j.Occupancy != r.OccupancyKey {
			return per.SeatPart{}, orgfacts.ErrConflict
		}
	} else if q.affects(p) {
		if carry[r.ID] != r.Version {
			return per.SeatPart{}, orgfacts.ErrConflict
		}
		delete(carry, r.ID)
	}
	return p, nil
}

// affects 仅处理本单影响期内同段的交集。
func (q SeatOrder) affects(p per.SeatPart) bool {
	for _, j := range q.Jobs {
		scope := j.Need.Scope
		if scope.From == "" {
			scope = j.Need.Period
		}
		if j.Need.Job == p.Job && (p.Period.Until == "" || scope.From < p.Period.Until) && (scope.Until == "" || p.Period.From < scope.Until) {
			return true
		}
	}
	return false
}

// source 按完整切片定位本次核准的稳定凭据。
func (q SeatOrder) source(p per.SeatPart) (SeatJob, bool) {
	for _, j := range q.Jobs {
		if j.Need.Job == p.Job && j.Need.Quota == p.Quota && seatCovers(j.Need.Period, p.Period) {
			return j, true
		}
	}
	return SeatJob{}, false
}

// saveSeats 同修订每段从第一片编号，任一插入错误交外层整体回滚。
func (q SeatOrder) saveSeats(ctx context.Context, tx *ent.Tx, parts []per.SeatPart) error {
	if len(parts) == 0 {
		return nil
	}
	next := make(map[string]int32)
	rows := make([]*ent.HcmPerSeatCreate, 0, len(parts))
	for _, p := range parts {
		next[p.Job]++
		row, err := q.createPart(tx, p, next[p.Job])
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	// 写入只有一个批次，不在循环中发请求。
	return tx.HcmPerSeat.CreateBulk(rows...).Exec(ctx)
}

// createPart 业务日直接保存为 date，不用运行环境的默认时区。
func (q SeatOrder) createPart(tx *ent.Tx, p per.SeatPart, slice int32) (*ent.HcmPerSeatCreate, error) {
	j, ok := q.source(p)
	if !ok {
		return nil, orgfacts.ErrConflict
	}
	d := q.Document
	row := tx.HcmPerSeat.Create().SetTenantID(d.TenantID).SetOriginBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetSegmentNo(p.Job).SetSliceNo(slice).SetQuotaKey(p.Quota).SetUnitKey(q.unitKey(p.Unit)).
		SetShareKey(j.Share).SetOccupancyKey(j.Occupancy).SetAmount("1").SetState("HELD")
	return seatPartDates(row, p.Period)
}

// seatPartDates 保留原日期字符串的日历日，拒绝非法上界。
func seatPartDates(row *ent.HcmPerSeatCreate, p orgfacts.Period) (*ent.HcmPerSeatCreate, error) {
	start, err := time.Parse(time.DateOnly, p.From)
	if err != nil {
		return nil, err
	}
	row.SetValidFrom(start)
	// 上界为空表示开放占用。
	if p.Until != "" {
		end, e := time.Parse(time.DateOnly, p.Until)
		if e != nil {
			return nil, e
		}
		row.SetValidUntil(end)
	}
	return row, nil
}
