// 待入职只从已送审且未执行的本账套现行单据投影，草稿和历史修订不进入名册。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
)

// dailyEntries 仅取当前账号实际覆盖的送审单。
func (r *dailyRead) dailyEntries() error {
	a := r.access.q
	query := r.Tx.HcmRevision.Query().Where(v.TenantID(a.Tenant), v.BookID(a.Book), v.FormKey("entry"), v.SubmittedAtNotNil(),
		v.SubjectKeyIn(slices.Collect(maps.Keys(r.stores))...), v.ApprovalStateIn("APPROVED", "PENDING", "BLOCKED"))
	if r.focus != nil {
		query.Where(v.ID(r.focus.revision))
	}
	rows, err := query.All(r.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := map[int64]*ent.HcmRevision{}
	for _, row := range rows {
		ids[row.ID] = row
	}
	// 只采用当前原单的关联。
	docs, err := r.Tx.HcmPerDocket.Query().Where(d.TenantID(a.Tenant), d.BookID(a.Book), d.Kind("ENTRY"), d.EmploymentIDIsNil(), d.RevisionIDIn(slices.Collect(maps.Keys(ids))...)).All(r.ctx)
	if err != nil {
		return err
	}
	return r.pendingDocs(ids, docs)
}

// pendingDocs 按本次修订关联执行结果，到岗建档后不再投影原申请。
func (r *dailyRead) pendingDocs(rows map[int64]*ent.HcmRevision, docs []*ent.HcmPerDocket) error {
	a := r.access.q
	runs, err := r.Tx.HcmExecution.Query().Where(e.TenantID(a.Tenant), e.BookID(a.Book), e.RevisionIDIn(slices.Collect(maps.Keys(rows))...)).All(r.ctx)
	if err != nil {
		return err
	}
	state := map[int64]string{}
	for _, run := range runs {
		state[run.RevisionID] = run.State
	}
	// 已办理、撤销和终止都不列入待入职。
	for _, doc := range docs {
		rev := rows[doc.RevisionID]
		progress := entryProgress(rev, doc, state[rev.ID])
		if progress == "" {
			continue
		}
		if err = r.offerEntry(rev, doc, progress); err != nil {
			return err
		}
	}
	return nil
}

// entryProgress 送审与终审后的授权状态独立于执行进度。
func entryProgress(rev *ent.HcmRevision, doc *ent.HcmPerDocket, run string) string {
	if slices.Contains([]string{"APPLIED", "CANCELLED", "TERMINATED", "WITHDRAWN", "REJECTED"}, run) {
		return ""
	}
	if rev.ApprovalState == "PENDING" {
		return "APPROVING"
	}
	// 已批准的执行和审批中断分开处理。
	if rev.ApprovalState == "BLOCKED" {
		return "APPROVAL_BLOCKED"
	}
	if slices.Contains([]string{"FAILED", "BLOCKED", "RESULT_UNKNOWN", "STAFF_CHECK"}, run) {
		return run
	}
	return rosterArrival(doc.Stage)
}

// offerEntry 以正式安排的公司、工资组、岗位和预计到岗日核权，姓名留至授权后读取。
func (r *dailyRead) offerEntry(rev *ent.HcmRevision, doc *ent.HcmPerDocket, progress string) error {
	t := approvalTicket{ticket: &ticket{row: rev}}
	if !t.decode() || t.body.Issued == nil || rev.CaseID != doc.CaseID || t.body.Store != fmt.Sprint(doc.OrgID) || t.body.Data.GetEmployerKey() != doc.CompanyKey {
		return roles.ErrConflict
	}
	a := t.body.Data
	state := "APPROVING"
	if rev.ApprovalState == "APPROVED" {
		state = "ARRIVAL"
	}
	dep, err := r.department(uint32(doc.OrgID), r.span.From)
	if err != nil {
		return err
	}
	// 主体、原单及门店全部从受控单据恢复。
	w := per.DailyWork{Root: doc.SubjectKey, ID: doc.ID, Kind: "ENTRY", Progress: progress, Valid: true, Submitted: true, Entry: a.GetArrivalDate(), From: r.span.From}
	w.Fields = map[string]string{"status": "待入职", "name": "", "company": doc.CompanyKey, "store": t.body.Store, "date": w.Entry, "department": dep, "payGroup": a.GetPayGroup(), "position": a.GetPositionKey(), "relation": a.GetRelation()}
	r.pending[w.ID] = doc
	return r.offer(w, doc.OrgID, state, nil)
}

// entryNames 只将已通过姓名授权的单据交给密文仓储。
func (r *dailyRead) entryNames() error {
	var docs []*ent.HcmPerDocket
	for _, a := range r.rows {
		if a.Work.Kind == "ENTRY" && r.pending[a.Work.ID].PersonID == nil {
			docs = append(docs, r.pending[a.Work.ID])
		}
	}
	if len(docs) == 0 {
		return nil
	}
	names, err := r.vault.DailyNames(r.ctx, r.Tx, docs)
	if err != nil {
		return err
	}
	// 现有档案由归根读取核准姓名。
	for _, a := range r.rows {
		if a.Work.Kind == "ENTRY" {
			a.Work.Fields["name"] = names[r.pending[a.Work.ID].RevisionID]
		}
	}
	return nil
}
