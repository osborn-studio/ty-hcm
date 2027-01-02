// 已报到而改期未能送审的原单，按查验时留存的锁期分清锁的是实际到岗日，还是原日与实到日之间的某一天。
package directory

import (
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
)

// lockedSpan 一段已锁的业务日，止日不含当天。
type lockedSpan struct {
	From  string `json:"from"`  // 首个锁定日
	Until string `json:"until"` // 锁定结束后的首日
}

// covers 判断业务日是否在这段锁期内。
func (s lockedSpan) covers(day string) bool { return s.From <= day && day < s.Until }

// pageLocks 一次取回本批受锁入职单的查验阻碍，查询数不按单增加。
func (x *workSession) pageLocks(cases map[int64]*pageTicket) error {
	var ids []int64
	for _, p := range cases {
		if p.doc.Kind == "ENTRY" && p.item.Issue == "PER_PERIOD_LOCK" {
			ids = append(ids, p.doc.RevisionID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 每次遇锁的查验都单独留存命中的锁期，按先后读取后以最近一次为准。
	rows, err := x.Tx.HcmPerArrivalCheck.Query().Where(c.TenantID(int64(x.Actor.TenantID)), c.BookID(x.Actor.BookID),
		c.RevisionIDIn(ids...), c.State("INVALID")).Order(ent.Asc(c.FieldID)).Select(c.FieldCaseID, c.FieldBlocks).All(x.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err = cases[row.CaseID].readLock(row.Blocks); err != nil {
			return err
		}
	}
	return nil
}

// readLock 解锁后的补充查验没有命中锁，保留原单受阻时的锁期说明。
func (p *pageTicket) readLock(raw []byte) error {
	var spans []lockedSpan
	if err := json.Unmarshal(raw, &spans); err != nil {
		return ErrConflict
	}
	if len(spans) > 0 {
		p.lockedDays = spans
	}
	return nil
}

// entryLock 实际到岗日被锁与仅变动期间的一天被锁是两种情况，分别说明。
func (p *pageTicket) entryLock() (string, string) {
	if p.arrivalDayLocked() {
		return "ARRIVAL_LOCK", "实际到岗日所在期间已锁定，请核实报到和查验依据"
	}
	return "CHANGE_LOCK", "改期涉及的期间已锁定，请核实报到和查验依据"
}

// arrivalDayLocked 按当前安排日报到的不涉及改期，锁的只能是这一天。日期不同须有锁期依据。
func (p *pageTicket) arrivalDayLocked() bool {
	plan := p.t.entryPlanDay
	if plan == "" && p.doc.EffectiveOn != nil {
		plan = p.doc.EffectiveOn.Format(time.DateOnly)
	}
	if p.arrivedBusinessDate == "" || p.arrivedBusinessDate == plan {
		return true
	}
	// 没有留存锁期时不能断言锁的就是实际到岗日。
	for _, span := range p.lockedDays {
		if span.covers(p.arrivedBusinessDate) {
			return true
		}
	}
	return false
}
