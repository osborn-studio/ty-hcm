// 待到岗查验只开放本次可执行原单的必看字段，不复用代录见证授权。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
)

// ArrivalPage 与到岗办理共用企业锁、执行版本、本人回避和门店授权。
func (w Workflow) ArrivalPage(ctx context.Context, id int64) (EntryReviewPage, error) {
	var page EntryReviewPage
	err := w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, true, func(x *workSession) error {
		e, err := x.executionTicket(id)
		if err != nil {
			return err
		}
		// 受阻、已办结或改期在审均不能通过原单取得身份资料。
		if e.owners == nil || e.owners.docket == nil || e.owners.docket.Kind != "ENTRY" || !e.arrivalPermit() || !e.arrivalIdentityPermit("identity.photo") {
			return ErrForbidden
		}
		v := ArrivalWork{ticket: e.approvalTicket, exec: e, docket: e.owners.docket}
		if err = v.open(); err != nil {
			return err
		}
		page, err = v.arrivalReview(w.ProfileStore)
		return err
	})
	return page, err
}

// arrivalReview 门店矩阵必须允许全部查验字段，逐项复用核验资料的留痕读取。
func (v *ArrivalWork) arrivalReview(store data.SecretRepo) (EntryReviewPage, error) {
	work, err := v.ticket.reviewWork()
	if err != nil {
		return EntryReviewPage{}, err
	}
	// 权限收窄时不允许带着残缺资料继续亲验。
	for _, field := range per.ArrivalFields() {
		if !work.Fields.Matrix.Allows("arrivalView", field, false) {
			return EntryReviewPage{}, ErrForbidden
		}
	}
	state, err := work.ReadVerifyState(v.ticket.ctx)
	if err != nil {
		return EntryReviewPage{}, err
	}
	return work.loadReviewPage(v.ticket.ctx, "ARRIVAL", store, EntryReviewPage{State: state})
}
