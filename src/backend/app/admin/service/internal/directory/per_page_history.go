// 只在工作台补充本人已经办过的历史步骤，不将历史决定作为当前办理授权。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"google.golang.org/protobuf/proto"
	"time"
)

// deskDecision 历史意见的提交与处理信息必须来自当时的同一修订。
type deskDecision struct {
	task *ent.HcmTask     // 本人已办的最后一个步骤
	rev  *ent.HcmRevision // 当时的提交凭据
}

// deskHistory 当前修订已在审批工作台中按原有权限复验，另查本绑定处理过的历史修订。
func (x *workSession) deskHistory(all []*approvalTicket) (map[int64]deskDecision, error) {
	if len(all) == 0 {
		return nil, nil
	}
	var ids []int64
	for _, t := range all {
		if t.owners != nil && t.row.PreviousID != nil {
			ids = append(ids, t.record.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 不读历史载荷和证件，只用修订编号关联处理人。
	rows, err := x.Tx.HcmRevision.Query().Where(r.TenantID(int64(x.Actor.TenantID)), r.BookID(x.Actor.BookID), r.CaseIDIn(ids...), r.SubmittedAtNotNil()).Select(r.FieldID, r.FieldCaseID, r.FieldSubmitterBindingID, r.FieldSubmittedAt).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.handledRevisions(rows)
}

// handledRevisions 每张原单按真实处理时间和任务号选最后一次本人决定。
func (x *workSession) handledRevisions(rows []*ent.HcmRevision) (map[int64]deskDecision, error) {
	var ids []int64
	byID := map[int64]*ent.HcmRevision{}
	for _, row := range rows {
		ids = append(ids, row.ID)
		byID[row.ID] = row
	}
	tasks, err := x.Tx.HcmTask.Query().Where(h.TenantID(int64(x.Actor.TenantID)), h.BookID(x.Actor.BookID), h.StateIn("APPROVED", "RETURNED"), h.HandledBy(int64(x.Actor.UserID)), h.AssigneeBindingID(x.me.BindingID), h.HandledAtNotNil(), h.RevisionIDIn(ids...)).Order(ent.Asc(h.FieldHandledAt, h.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 一张原单在我已办理中只计一次。
	out := map[int64]deskDecision{}
	for _, task := range tasks {
		rev := byID[task.RevisionID]
		out[rev.CaseID] = deskDecision{task, rev}
	}
	return out, nil
}

// maySeeDecision 当前实际授权和实际办理身份须同时满足。
func (t *approvalTicket) maySeeDecision(task *ent.HcmTask) bool {
	if valueOf(task.HandledBy) != int64(t.Actor.UserID) || valueOf(task.AssigneeBindingID) != t.me.BindingID {
		return false
	}
	if task.State == "APPROVED" {
		return t.permit(t.me, task.NodeCode, task.NodeCode, "PENDING")
	}
	return task.State == "RETURNED" && t.permit(t.me, "return", task.NodeCode, "PENDING")
}

// deskItem 本次换稿不抹掉前次已办，也不给历史经办授予当前稿操作权。
func (t *approvalTicket) deskItem(old deskDecision) *api.WorkItem {
	i := t.approvalItem()
	if i != nil && i.Handled || old.task == nil || t.owners == nil || t.entryStore(t.body.Object) != t.body.Store || !t.maySeeDecision(old.task) {
		return i
	}
	if i == nil {
		i = t.pageWork()
		i.Title = t.personnelTitle()
	}
	i.Handled = true
	return i
}

// addHistory 已处理日期和意见仅适用于本人本次可见的已办理记录。
func (p *pageTicket) addHistory(d deskDecision, tab string) {
	i, t := p.item, p.t
	if d.task == nil || !i.Handled || i.HandledAt != nil {
		return
	}
	i.HandledAt = proto.String(d.task.HandledAt.UTC().Format(time.RFC3339))
	i.Decision = proto.String(map[string]string{"APPROVED": "同意", "RETURNED": "退回"}[d.task.State])
	if p.read("opinion") {
		i.Opinion = d.task.Reason
	}
	if tab != "handled" {
		return
	}
	// 当前稿创建时间和新提交人不能替代处理时的事实。
	i.SubmittedAt = proto.String(d.rev.SubmittedAt.UTC().Format(time.RFC3339))
	i.Submitter = nil
	if m := t.owners.assigned[valueOf(d.rev.SubmitterBindingID)]; m.BindingID != 0 {
		if user := t.team.Members[m.MemberID]; user != nil && user.BindingID == m.BindingID {
			i.Submitter = proto.String(user.Name)
		}
	}
}
