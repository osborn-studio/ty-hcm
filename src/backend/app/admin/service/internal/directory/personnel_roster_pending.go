// 待入职和撤回等历史来自原单，草稿与已经生效的原单不生成第二条关系。
package directory

import (
	"fmt"
	// 仅取已命中门店。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"time"
)

// applications 只读取当前账套已送审的人员表单。
func (x *rosterSession) applications() error {
	if x.query.View != "PENDING" && x.query.View != "HISTORY" {
		return nil
	}
	rows, err := x.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(x.access.q.Tenant), hcmrevision.BookID(x.Actor.BookID),
		hcmrevision.SubjectKeyIn(slices.Collect(maps.Keys(x.stores))...), hcmrevision.FormKey("entry"), hcmrevision.FormVersion("1"),
		hcmrevision.SubmittedAtNotNil(), hcmrevision.ApprovalStateNotIn("DRAFT", "VOID")).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	return x.withExecutions(rows)
}

// withExecutions 批量取同一批次的生效指令。
func (x *rosterSession) withExecutions(rows []*ent.HcmRevision) error {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	execs, err := x.Tx.HcmExecution.Query().Where(hcmexecution.TenantID(x.access.q.Tenant), hcmexecution.BookID(x.Actor.BookID), hcmexecution.RevisionIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	labels, err := x.pendingNumbers(ids)
	if err != nil {
		return err
	}
	return x.joinApplications(rows, execs, labels)
}

// joinApplications 以修订为键合并同范围内的执行和号额状态。
func (x *rosterSession) joinApplications(rows []*ent.HcmRevision, execs []*ent.HcmExecution, labels map[int64]string) error {
	byID := map[int64]*ent.HcmExecution{}
	for _, e := range execs {
		byID[e.RevisionID] = e
	}
	// 原单和指令必须指向同一修订。
	for _, r := range rows {
		if err := x.application(r, byID[r.ID], labels[r.ID]); err != nil {
			return err
		}
	}
	return nil
}

// application 未执行的有效申请按预计到岗日查询。
func (x *rosterSession) application(r *ent.HcmRevision, e *ent.HcmExecution, label string) error {
	t := approvalTicket{ticket: &ticket{row: r}}
	if !t.decode() || r.BusinessDate == nil {
		return roles.ErrConflict
	}
	state := r.ApprovalState
	if e != nil {
		state = e.State
	}
	if state == "APPLIED" {
		return nil
	}
	// 撤销和终止后只读历史。
	history := slices.Contains([]string{"WITHDRAWN", "RETURNED", "TERMINATED", "CANCELLED", "REJECTED"}, state)
	if history != (x.query.View == "HISTORY") {
		return nil
	}
	// 当前待入职只给号额或沿用结论，历史已关单不再显示仍有留额。
	if !history {
		value := pendingStaff(r, t.body.Data.GetStaffNo(), label)
		t.body.Data.StaffNo = &value
	}
	return x.pendingFact(t, r, e, state)
}

// pendingFact 无正式雇佣的申请不返回可用于修改人员的标识。
func (x *rosterSession) pendingFact(t approvalTicket, r *ent.HcmRevision, e *ent.HcmExecution, state string) error {
	d := t.body.Data
	day := r.BusinessDate.Format(time.DateOnly)
	span, err := per.BusinessPeriod(day, day)
	if err != nil || d.GetArrivalDate() != day {
		return roles.ErrConflict
	}
	// 工作地只取原单受控门店。
	org, err := per.RecordID(t.body.Store)
	if err != nil {
		return roles.ErrConflict
	}
	x.sources = append(x.sources, orgDigest(r.ID, r.Version, e, d.GetStaffNo()))
	return x.include(rosterFact{raw: rosterApplication(t.body, r, state), span: span, org: uint32(org)})
}

// rosterApplication 预留段号仅作为申请标识，人员号和雇佣号保持空。
func rosterApplication(p approvalPayload, r *ent.HcmRevision, state string) *api.PersonnelRosterItem {
	d := p.Data
	return &api.PersonnelRosterItem{CaseId: fmt.Sprint(r.CaseID), RevisionNo: fmt.Sprint(r.RevisionNo), Store: p.Store, StaffNo: d.GetStaffNo(),
		Company: d.GetEmployerKey(), Position: d.GetPositionKey(), Relation: d.GetRelation(), PayGroup: d.GetPayGroup(), SegmentNo: p.Segment, Status: state, Kind: "ENTRY"}
}
