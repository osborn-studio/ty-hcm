// 统一按受理原单和真实雇主留号，调店、支援、兼职不新领别的工号。
package directory

import (
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// needsNumber 只有新工作需要核对本公司主号，改期沿用原预留。
func (t *approvalTicket) needsNumber() bool {
	if t.dateChild() {
		return false
	}
	p := t.body.Term
	return t.owners != nil && (t.row.FormKey == "entry" || p != nil && p.Target != nil && p.Target.Company != p.Company)
}

// staffOrder 缺少新核准号段不能沿用其他公司的序列。旧政策仅在未切换、无新号段时按原批准收口。
func (t *approvalTicket) staffOrder() (*data.NumberRequest, error) {
	if !t.needsNumber() {
		return nil, nil
	}
	if t.row.AcceptNo == nil || t.row.BusinessDate == nil {
		return nil, ErrConflict
	}
	q := t.numberReference(*t.row.AcceptNo)
	if t.seat.OriginalUnit() != "" {
		exists, err := t.Tx.HcmPerSeries.Query().Where(s.TenantID(t.row.TenantID), s.CompanyKey(q.Lookup.Company)).Exist(t.ctx)
		if err != nil || !exists {
			return nil, err
		}
	}
	return t.prepareStaffOrder(q)
}

// prepareStaffOrder 新人在本人核实后沿登记主体预留，正式人员必须另查公司主号。
func (t *approvalTicket) prepareStaffOrder(q *data.NumberRequest) (*data.NumberRequest, error) {
	d := t.owners.docket
	q.Lookup.Root = d.SubjectKey
	if t.row.BusinessDate != nil {
		q.Lookup.Start = t.row.BusinessDate.Format(time.DateOnly)
	}
	// 初次申请还未核准业务日，预览使用送审原件上已核准的日期。
	if d.PersonID == nil {
		if err := t.verifiedApplicant(d); err != nil {
			return nil, err
		}
	}
	if err := t.staffHistory(q, d); err != nil {
		return nil, err
	}
	return q, nil
}

// verifiedApplicant 临时号和单纯开户不能用来预订新号。
func (t *approvalTicket) verifiedApplicant(d *ent.HcmPerDocket) error {
	if d.Kind != "ENTRY" {
		return ErrConflict
	}
	row, err := t.Tx.HcmPerRegistration.Query().Where(g.TenantID(d.TenantID), g.IssueBookID(d.BookID), g.CaseID(d.CaseID),
		g.SubjectKey(d.SubjectKey), g.CompanyKey(d.CompanyKey), g.AliasIDIsNil(), g.VerifiedRefNotNil()).ForShare().Only(t.ctx)
	// 缺当前登记属于办理冲突，保留数据库原始错误供上层重试。
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if row.SubjectKey == row.RegKey || valueOf(row.VerifiedRef) == "" {
		return ErrConflict
	}
	return nil
}

// submitSeats 一笔送审只登记一次受理次序，免预占也使用相同号段复核。
func (t *approvalTicket) submitSeats(hold bool) error {
	// 改期子单只补新增日期段的差额占位，沿用原单工号。
	if t.dateChild() {
		return t.submitDateSeats()
	}
	number, err := t.staffOrder()
	if err != nil {
		return numberError(err)
	}
	// 送审即占或免占均走整单预留。
	if hold || t.seat.ExemptOffer > 0 {
		return t.reserveSeats(number)
	}
	if number != nil {
		_, err = data.ReserveNumber(t.ctx, t.Tx, *number)
	}
	return numberError(err)
}

// submitDateSeats 早到追加差额，晚到没有新增日期不重复占位。
func (t *approvalTicket) submitDateSeats() error {
	_, added := (data.DateSpan{Original: t.seat.Arrival, Next: t.body.Data.GetArrivalDate()}).Additions()
	if !added {
		return nil
	}
	return t.reserveSeats(nil)
}

// numberError 原单外不暴露号主、待核人数或他店的履历。
func numberError(err error) error {
	for _, reason := range []error{perstore.ErrNumberRule, perstore.ErrSeriesMissing, perstore.ErrSeriesPolicy, perstore.ErrSeriesChanged, perstore.ErrNumberOverflow,
		perstore.ErrSeriesSuspended, perstore.ErrNumberWaiting, perstore.ErrStaffOwnerMissing, perstore.ErrNumberHoldMissing} {
		if errors.Is(err, reason) {
			return ErrConflict
		}
	}
	return seatError(err)
}

// approvalNumber 复核接收或终审当前仍能使用本单原号额，原登记以外的旧审批沿旧流程。
func (t *approvalTicket) approvalNumber() error {
	if !t.needsNumber() {
		return nil
	}
	lookup, err := t.termLookup()
	if err != nil {
		return err
	}
	// 调入使用接收方原件，入职使用原核准安排。
	if p := t.body.Term; p == nil {
		err = t.approvalUnit(lookup)
	} else if t.body.Selection == nil {
		t.seat, err = lookup.TransferSeat(t.ctx, t.Tx.Client(), *p)
	}
	if err != nil {
		return err
	}
	// 按与送审相同的原经办、人员归根和目标公司重读完整号史。
	q, err := t.staffOrder()
	if err != nil || q == nil {
		return numberError(err)
	}
	return numberError(q.CheckReservation(t.ctx, t.Tx))
}
