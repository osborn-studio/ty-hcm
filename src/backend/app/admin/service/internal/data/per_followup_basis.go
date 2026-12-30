// 新旧交接按可核日覆盖对照，不能按同月或同一工作猜测已付金额。
package data

import (
	"context"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// LegacyCoverage 由上层从同一原来源按日核实，旧件仍按月份保存。
type LegacyCoverage struct {
	Handoff    int64  `json:"handoff"`    // 旧月交接
	Receipt    string `json:"receipt"`    // 旧回执
	State      string `json:"state"`      // 本日已结或未结
	Proof      string `json:"proof"`      // 日覆盖核实凭据
	Difference string `json:"difference"` // 本日未结差异
}

// validKind 不开放客户端自行指定补差，单发仅限真实工作。
func (q FollowupRequest) validKind() bool {
	switch q.Source.Kind {
	case "ATTENDANCE", "PAY", "DISPUTE", "HANDOFF", "ACCESS", "CUSTOM":
		return q.Change == nil || q.Change.PaidBasis == 0
	case "SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "SECONDMENT":
		// 只接续原工作人工前件，锁内继续核对责任人、前件和修订。
		return q.Change != nil && q.Change.Prior > 0 && q.Change.PaidBasis == 0 &&
			q.EmploymentID > 0 && q.ArrivalID == 0 && q.Target == ""
	case "PAID":
		// 拒收后的单发接续不带补差依据，锁内按真实前件判定。
		return q.routing() == "WORK" && (q.Change == nil || q.Change.PaidBasis >= 0)
	default:
		return false
	}
}

// validBasis 与已确认单发逐项核对，不以同一修订或字面来源相同代替。
func (q FollowupRequest) validBasis(day perstore.FollowupDay, rows []*ent.HcmPerFollowup, h followupLedger) bool {
	if q.Source.Kind != "PAID" {
		return true
	}
	// 无补差依据只能接续明确拒收的单发，旧版重试仍回查当时的前件。
	id := q.Change.PaidBasis
	if _, ok := q.Legacy[day.Period]; ok {
		first := h.handoffs[followupID(rows[0].HandoffID)]
		return first != nil && first.Kind == "ADJUST" && followupID(first.PaidBasisID) == id
	}
	for _, row := range rows {
		if id == 0 && row.ID == q.Change.Prior || id != 0 && followupID(row.HandoffID) == id {
			return q.paidResult(day, row, h)
		}
	}
	return false
}

// paidResult 交接确认只证明指令已知，结清状态取同一明细的实际回执结果。
func (q FollowupRequest) paidResult(day perstore.FollowupDay, row *ent.HcmPerFollowup, h followupLedger) bool {
	original := h.handoffs[followupID(row.HandoffID)]
	if original == nil || original.BookID != q.BookID || original.TenantID != q.Source.TenantID || followupID(original.EmploymentID) != q.EmploymentID {
		return false
	}
	if original.Kind != "PAID" || original.State != "CONFIRMED" || original.ReceiptRef == nil || original.PeriodKey != day.Period {
		return false
	}
	// 交接已确认且投递有最终回执时，只有明确拒收仍为未结待办。
	if !h.canCorrect(row) {
		return false
	}
	if q.Change.PaidBasis == 0 {
		return row.Status == "PENDING" && row.ClosedAt == nil
	}
	return row.Status == "CLOSED" && row.ClosedAt != nil
}

// checkLegacy 同一来源可能跨月，按原账、工作和来源批量查旧指令。
func (q FollowupRequest) checkLegacy(ctx context.Context, tx *ent.Tx, days []perstore.FollowupDay) error {
	return q.checkLegacyLinks(ctx, tx, days, followupLedger{})
}

// checkLegacyLinks 读取同一工作、同一来源的旧月件，不从其他月件推断日覆盖。
func (q FollowupRequest) checkLegacyLinks(ctx context.Context, tx *ent.Tx, days []perstore.FollowupDay, history followupLedger) error {
	if q.EmploymentID == 0 && len(q.Legacy) == 0 {
		return nil
	}
	kind := q.Source.Kind
	if kind == "PAY" {
		kind = "SETTLEMENT"
	}
	rows, err := tx.HcmPerHandoff.Query().Where(hcmperhandoff.TenantID(q.Source.TenantID), hcmperhandoff.BookID(q.BookID),
		hcmperhandoff.EmploymentID(q.EmploymentID), hcmperhandoff.FormatCode("LEGACY"), hcmperhandoff.SourceItem(q.Source.Origin),
		hcmperhandoff.Kind(kind)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 已有人工事项只更正本项核实结论，不生成日件或改写月件。
	if q.manualExitCorrection(days, rows, history) {
		return nil
	}
	// 同月多版须逐版核清，不自行择一投递。
	return q.coveredDays(days, rows)
}

// coveredDays 缺逐日证据、对方仍在途或单据对应错误时暂停整个范围。
func (q FollowupRequest) coveredDays(days []perstore.FollowupDay, rows []*ent.HcmPerHandoff) error {
	byMonth := make(map[string]*ent.HcmPerHandoff)
	for _, h := range rows {
		key := strings.ReplaceAll(h.PeriodKey, "-", "")
		if byMonth[key] != nil {
			return roles.ErrConflict
		}
		byMonth[key] = h
	}
	return q.matchMonths(days, byMonth)
}

// matchMonths 已选旧证据必须能回指原月件。
func (q FollowupRequest) matchMonths(days []perstore.FollowupDay, byMonth map[string]*ent.HcmPerHandoff) error {
	for _, d := range days {
		cover, ok := q.Legacy[d.Period]
		if d.From == nil {
			if ok || len(byMonth) > 0 {
				return roles.ErrConflict
			}
			continue
		}
		// 同月各日分别采用核过的结论。
		old := byMonth[d.From.Format("200601")]
		if ok != (old != nil) || ok && (!cover.matches(old) || !q.monthPayment(cover, old)) {
			return roles.ErrConflict
		}
	}
	return nil
}

// matches 只接受已确认且回执完全对应的旧交接，未知日或待查日不发。
func (c LegacyCoverage) matches(h *ent.HcmPerHandoff) bool {
	if c.Handoff != h.ID || h.State != "CONFIRMED" || h.ReceiptRef == nil || *h.ReceiptRef != c.Receipt || !perstore.FollowupRef(c.Proof) {
		return false
	}
	return c.State == "CLOSED" && c.Difference == "" || c.State == "OPEN" && perstore.FollowupRef(c.Difference) && c.Difference != h.PayloadRef
}

// monthPayment 已确认月单发只允许重读已结结果或按本次核准的差额补差。
func (q FollowupRequest) monthPayment(c LegacyCoverage, old *ent.HcmPerHandoff) bool {
	if q.Source.Kind != "PAID" {
		return true
	}
	if strings.TrimSpace(c.Receipt) == "" {
		return false
	}
	if q.Change == nil {
		return c.State == "CLOSED"
	}
	return q.Change.PaidBasis == old.ID && q.Change.Difference != old.PayloadRef &&
		(c.State == "CLOSED" || c.Difference == q.Change.Difference)
}

// newDay 日版起点只有本日已核过的旧月单发才能直接补差。
func (q FollowupRequest) newDay(day perstore.FollowupDay) (*dailyFollowup, int64, error) {
	if q.Resume {
		return nil, 0, roles.ErrConflict
	}
	if c := q.Change; c != nil {
		if !c.startsMonth(q) || q.Legacy[day.Period].Handoff != c.PaidBasis {
			return nil, 0, roles.ErrConflict
		}
		return &dailyFollowup{day: day}, 0, nil
	}
	if q.Legacy[day.Period].State == "CLOSED" {
		return nil, 0, nil
	}
	return &dailyFollowup{day: day}, 0, nil
}

// payload 只交接已核实的本次差额，原件凭据仍留证据链。
func (q FollowupRequest) payload(period string) string {
	if q.Change != nil {
		return q.Change.Difference
	}
	if c, ok := q.Legacy[period]; ok {
		return c.Difference
	}
	return q.Proof
}

// verifyWork 真实雇佣必须与原报到、企业、人员和公司一致，未归根的跨账映射先停。
func (q FollowupRequest) verifyWork(ctx context.Context, tx *ent.Tx) error {
	if q.EmploymentID == 0 {
		return nil
	}
	s := q.Source
	work, err := tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(s.TenantID), hcmperemployment.ID(q.EmploymentID), hcmperemployment.EmployerKey(q.Company), hcmperemployment.OriginBookID(q.BookID)).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	// 无报到依据时，按企业内稳定工作主键单列命名空间。
	key := "WORK." + strconv.FormatInt(work.ID, 10)
	if work.EpisodeKey != nil {
		key = *work.EpisodeKey
	}
	if s.Episode != key {
		return roles.ErrConflict
	}
	_, err = tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(s.TenantID), hcmperperson.ID(work.PersonID), hcmperperson.PersonKey(q.Subject)).Only(ctx)
	return err
}

// manualExitCorrection 只承接同一离职修订下无期间的已结人工前件，拒绝替代系统回执。
func (q FollowupRequest) manualExitCorrection(days []perstore.FollowupDay, rows []*ent.HcmPerHandoff, history followupLedger) bool {
	if q.Change == nil || q.Target != "" || len(q.Legacy) != 0 || len(days) != 1 || days[0].From != nil || len(rows) != 1 {
		return false
	}
	monthly := rows[0]
	manual := monthly.State == "MANUAL" || monthly.State == "PENDING" || monthly.State == "VERIFY"
	if monthly.RevisionID != q.RevisionID || monthly.ReceiptRef != nil || !manual {
		return false
	}
	// 已锁明细按版次升序排列，后续仍由 correct 比对版次、并发版本和更正凭据。
	chain := history.days[days[0].Period]
	if len(chain) == 0 {
		return false
	}
	return q.closedExitPredecessor(chain[len(chain)-1])
}

// closedExitPredecessor 已结前件须属于原单及原工作，不能跨修订或接续已失效的行。
func (q FollowupRequest) closedExitPredecessor(prior *ent.HcmPerFollowup) bool {
	return prior.ID == q.Change.Prior && prior.CaseID == q.CaseID && prior.RevisionID == q.RevisionID &&
		followupID(prior.EmploymentID) == q.EmploymentID && prior.Routing == "MANUAL" && prior.Status == "CLOSED" &&
		prior.ClosedAt != nil && prior.SupersededAt == nil
}
