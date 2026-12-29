// 审批只读编制，复用正式单位识别与送审切片算法。任何情况都不新增或释放占用。
package directory

import (
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	caprow "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// compareLedger 仅在本次锁内组装有权岗位的全量账。
type compareLedger struct {
	duty   string                        // 经办只用经办字段权限
	scopes map[string]perstore.SeatScope // 企业内额度与岗位所在范围
	limits []per.SeatLimit               // 核准容量期间
	parts  []per.SeatPart                // 包括本单预占的有效切片
	held   []bool                        // 与切片同序，区分预留和实占
}

// seatFacts 免占和支援无独立编制，禁止由份额推算人数。
func (c *comparison) seatFacts() error {
	l := compareLedger{duty: c.duty(), scopes: map[string]perstore.SeatScope{}}
	keys := l.collect(c.posts)
	if len(keys) == 0 {
		return nil
	}
	if err := l.load(c, keys); err != nil {
		return err
	}
	// 仅在内存计算逐岗缺额。
	for _, p := range c.posts {
		if err := l.project(p, c.day); err != nil {
			return err
		}
	}
	return nil
}

// collect 仅收集可以显示编制的范围。
func (l *compareLedger) collect(posts []*comparePost) []string {
	if l.duty == "" {
		l.duty = "approvalView"
	}
	var keys []string
	for _, p := range posts {
		if !p.fields.Allows(l.duty, "balance", false) {
			continue
		}
		// 不改占额的段仅投影结论，不额外查询名额。
		p.row.Change = &p.change
		if p.change == "NONE" {
			continue
		}
		l.scopes[p.need.Quota] = perstore.SeatScope{Company: p.keys.Company, Org: numericStore(p.keys.Store)}
		keys = append(keys, p.need.Quota)
	}
	return keys
}

// load 剔除已被替换和只释放过预占的行，保留实际历史。
func (l *compareLedger) load(c *comparison, keys []string) error {
	tenant := c.row.TenantID
	caps, err := c.Tx.HcmPerCapacity.Query().Where(caprow.TenantID(tenant), caprow.QuotaKeyIn(keys...), caprow.SupersededByIsNil()).All(c.ctx)
	if err != nil {
		return err
	}
	for _, r := range caps {
		scope := l.scopes[r.QuotaKey]
		if scope.Org != r.OrgID || scope.Company != r.CompanyKey {
			return ErrConflict
		}
		l.limits = append(l.limits, per.SeatLimit{Quota: r.QuotaKey, Period: rosterSpan(r.ValidFrom, r.ValidUntil), Limit: r.LimitCount, Version: r.Version})
	}
	// 一次读取全部涉及额度的在用单位。
	rows, err := c.Tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, seat.TenantID(tenant), seat.QuotaKeyIn(keys...), seat.SupersededByIsNil(),
		seat.Or(seat.StateIn("HELD", "USED"), seat.SegmentIDNotNil())).Order(ent.Asc(seat.FieldID)).All(c.ctx)
	if err != nil {
		return err
	}
	return l.index(c, rows)
}

// index 旧版单位按冻结来源换算，一份实际单位只算一席。
func (l *compareLedger) index(c *comparison, rows []*ent.HcmPerSeat) error {
	var units map[int64]int32
	var err error
	// 仅有新增时才需解析单位用于分配。没有容量原件的旧岗只列退占影响。
	if len(l.limits) > 0 {
		units, err = perstore.SeatUnits(c.ctx, c.Tx, rows, l.scopes)
	}
	if err != nil {
		return err
	}
	for _, r := range rows {
		l.parts = append(l.parts, per.SeatPart{Job: r.SegmentNo, Quota: r.QuotaKey, Unit: units[r.ID], Period: rosterSpan(r.ValidFrom, r.ValidUntil)})
		l.held = append(l.held, r.State == "HELD")
	}
	return nil
}

// project 首日余额与整段缺额分列；本单已预占的单位会由送审算法沿用。
func (l *compareLedger) project(p *comparePost, day string) error {
	if p.row.Change == nil || p.change == "NONE" || len(l.limits) == 0 && p.change != "ADD" {
		return nil
	}
	if p.change == "ADD" || p.change == "KEEP" {
		day = p.need.Period.From
	}
	l.count(p, day)
	// 已有预占视为本段继续占用。
	var gap *per.SeatGap
	shortage := int32(0)
	if p.change == "ADD" {
		_, err := per.PlanSeats([]per.SeatNeed{p.need}, l.limits, l.parts)
		if errors.As(err, &gap) {
			shortage = 1
		} else if err != nil {
			return err
		}
	}
	p.row.Shortage = &shortage
	return nil
}

// count 额度和预占均按业务日所在的半开期间计数，不暴露占用人。
func (l *compareLedger) count(p *comparePost, day string) {
	var used, held int32
	for i, r := range l.parts {
		if r.Quota != p.need.Quota || !atDay(day, r.Period) {
			continue
		}
		if l.held[i] {
			held++
		} else {
			used++
		}
	}
	// 容量缺版时不以零伪装核准上限。
	p.row.Used, p.row.Held = &used, &held
	for _, limit := range l.limits {
		if limit.Quota != p.need.Quota || !atDay(day, limit.Period) {
			continue
		}
		left := limit.Limit - used - held
		p.row.Capacity, p.row.Available = &limit.Limit, &left
	}
}
