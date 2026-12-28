// 到岗异议站内提示只对原单当前经办开放。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/per"
)

// noticeKey 发送和读取共同使用本单、经办成员和当前绑定定位收件人。
func (v *ArrivalWork) noticeKey() string {
	d := v.docket
	return "arrivalNotice:" + orgDigest(d.CaseID, d.OwnerMember, d.OwnerBindingID)
}

// ArrivalNotices 在企业锁内重验原单现经办和本店办理资格。
func (w Workflow) ArrivalNotices(ctx context.Context, in *api.PersonnelArrivalDetailRequest) (*api.PersonnelArrivalNoticeList, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.GetCaseId() {
		return nil, ErrInvalid
	}
	out := &api.PersonnelArrivalNoticeList{CaseId: in.GetCaseId()}
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		v, err := x.arrivalBase(id)
		if err != nil {
			return err
		}
		// 仅有到岗或处置权不能代替当前经办，员工本人回避。
		h, ok := v.ticket.currentHandler()
		if !ok || h != workActor(v.exec.me) || !v.exec.entryHandler() || v.exec.partyRoot(v.exec.me.Person) == v.exec.partyRoot(v.docket.SubjectKey) {
			return ErrForbidden
		}
		return v.readNotices(out)
	})
	return out, err
}

// readNotices 只查最近一百条已完成提示的时点，不读取事件正文和异议说明。
func (v *ArrivalWork) readNotices(out *api.PersonnelArrivalNoticeList) error {
	d := v.docket
	rows, err := v.ticket.Tx.HcmEvent.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID),
		ev.EventCode("PER_ARRIVAL_NOTICE"), ev.ObjectKey(v.noticeKey()), ev.Outcome("COMPLETED")).
		Order(ent.Desc(ev.FieldCreatedAt), ent.Desc(ev.FieldID)).Limit(100).Select(ev.FieldCreatedAt).All(v.ticket.ctx)
	if err != nil {
		return err
	}
	// 与字段变更提示沿用相同的 UTC 时点格式。
	for _, row := range rows {
		out.ChangedAt = append(out.ChangedAt, row.CreatedAt.UTC().Format(time.RFC3339Nano))
	}
	return nil
}
