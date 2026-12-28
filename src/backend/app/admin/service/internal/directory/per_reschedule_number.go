// 改期仅验证原单号额或经核准的本人旧号，子单不能取得第二次留号。
package directory

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// dateNumber 以原受理顺序和拟生效日复核旧号归属或同代留号。
func (t *approvalTicket) dateNumber(w *RescheduleWork, day string) error {
	q, err := t.staffOrder()
	if err != nil {
		return numberError(err)
	}
	if q == nil || q.Revision != w.Root.Rev.ID || q.CaseID != w.Root.Doc.CaseID || q.Lookup.Company != w.Root.Doc.CompanyKey {
		return ErrConflict
	}
	q.Lookup.Start = day
	return t.readDateNumber(w, q)
}

// readDateNumber 已核尽、待核和临时等待分别判断，旧号只走原归属核实。
func (t *approvalTicket) readDateNumber(w *RescheduleWork, q *data.NumberRequest) error {
	err := q.CheckReservation(t.ctx, t.Tx)
	switch {
	case errors.Is(err, perstore.ErrNumberOverflow):
		// 仅可信的双核水位可作为号尽依据。
		series, err := q.Exhausted(t.ctx, t.Tx)
		if err != nil {
			return numberError(err)
		}
		w.NumberExhausted = series != nil
		w.NumberWaiting = series == nil
	case errors.Is(err, perstore.ErrNumberWaiting), errors.Is(err, perstore.ErrSeriesSuspended):
		w.NumberWaiting = true
	default:
		return numberError(err)
	}
	return nil
}

// reviewDateNumber 终审从原批准重建号额依据，不能只看提交时的状态。
func (t *approvalTicket) reviewDateNumber(root *data.RescheduleRoot) error {
	rows, err := t.approvalTickets(root.Doc.CaseID)
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].row.ID != root.Rev.ID || rows[0].Value.State != "APPROVED" {
		return ErrConflict
	}
	// 终审与预览沿同一原修订核号，等待和号尽均不批准。
	w := &RescheduleWork{Root: root}
	if err = rows[0].dateNumber(w, t.body.Data.GetArrivalDate()); err != nil {
		return err
	}
	if w.NumberExhausted || w.NumberWaiting {
		return ErrConflict
	}
	return nil
}
