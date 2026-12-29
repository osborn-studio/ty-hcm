// 实际送审和到岗状态分别核实，不能从客户端携带的进度标志或旧工号推断。
package directory

import (
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// project 只允许本次同门店、同主体和当前修订进入待入职，真实工作从另一入口装入。
func (x *pendingRecords) project(r *DailyAssignment) (string, error) {
	v := x.dockets[r.Work.ID]
	if v == nil || v.CompanyKey != r.Company || v.OrgID != r.Org || v.SubjectKey == "" || r.Work.Root != v.SubjectKey {
		return "", roles.ErrConflict
	}
	parent, rev := x.cases[v.CaseID], x.revisions[v.RevisionID]
	if parent == nil || rev == nil || parent.CompanyKey != v.CompanyKey || rev.CaseID != parent.ID || parent.CurrentNo != rev.RevisionNo {
		return "", roles.ErrConflict
	}
	if rev.SubmittedAt == nil || rev.SubmittedAt.After(r.Request.At) {
		return "", roles.ErrConflict
	}
	// 与原审批动作分开，只使用业务状态，不能据此批准或接手。
	progress := x.progress(v, rev)
	if !pendingPermit(progress, r.Request.State) || !x.populate(r, v, rev, progress) {
		return "", roles.ErrConflict
	}
	return orgDigest(v.ID, v.Version, v.Stage, rev.ID, rev.Version, parent.Version, r.Work.Entry, r.Work.From, progress), nil
}

// pendingPermit 审批任务与报到办理使用不同的资料许可，空状态不参与展示。
func pendingPermit(progress, state string) bool {
	approving := progress == "APPROVING" || progress == "APPROVAL_BLOCKED"
	return progress != "" && approving == (state == "APPROVING")
}

// populate 已核档案使用保留人姓名。未建档时只接受本次原单资料源已核的姓名。
func (x *pendingRecords) populate(r *DailyAssignment, v *ent.HcmPerDocket, rev *ent.HcmRevision, progress string) bool {
	day := v.EffectiveOn
	if day == nil {
		day = rev.BusinessDate
	}
	if day == nil || day.IsZero() {
		return false
	}
	fields := x.entryFields(v, r.Work)
	if fields == nil {
		return false
	}
	// 由送审日开始计数，计划日期只用于展示。
	r.Work = rosterEntry(r.Work, fields)
	r.Work.Reentry = v.PersonID != nil
	r.Work.Progress, r.Work.Entry = progress, firstText(x.planDays[rev.ID], day.Format(time.DateOnly))
	r.Work.From = rev.SubmittedAt.In(x.zone).Format(time.DateOnly)
	fields["date"] = r.Work.Entry
	return r.stage() && r.Work.Fields["name"] != ""
}

// entryFields 正式人员单以实际关联的保留人给出姓名，新人则只接受上游已授权的原单。
func (x *pendingRecords) entryFields(v *ent.HcmPerDocket, w per.DailyWork) map[string]string {
	fields := maps.Clone(w.Fields)
	if fields == nil || v.PersonID == nil {
		return fields
	}
	root := x.persons[*v.PersonID]
	if root == nil || root.PersonKey != v.SubjectKey {
		return nil
	}
	fields["name"] = root.DisplayName
	return fields
}

// rosterEntry 待入职没有工作、主号、历史号和离职截止；重入标记只取已核准的原单归属。
func rosterEntry(w per.DailyWork, fields map[string]string) per.DailyWork {
	delete(fields, "phone")
	for _, key := range []string{"staffNo", "department", "payGroup", "status"} {
		if _, ok := fields[key]; ok {
			fields[key] = ""
		}
	}
	return per.DailyWork{Kind: "ENTRY", ID: w.ID, Root: w.Root, CompanyID: w.CompanyID, Fields: fields, Submitted: true, Valid: true}
}

// progress 审批待办、执行结果与人员在办阶段不一致时不展示过期内容。
func (x *pendingRecords) progress(v *ent.HcmPerDocket, r *ent.HcmRevision) string {
	a, e := x.tasks[r.ID], x.executions[r.ID]
	if r.ApprovalState != "APPROVED" {
		if e != nil {
			return ""
		}
		return rosterApproval(v, r, a)
	}
	if a != nil {
		return ""
	}
	return rosterExecution(rosterArrival(v.Stage), e)
}

// rosterExecution 执行终态不能重复进入待入职，未知结果只允许按原键回查。
func rosterExecution(stage string, e *ent.HcmExecution) string {
	if stage == "" || e == nil {
		return stage
	}
	// 执行结果仍在查询时覆盖原定节点，终态退出待入职。
	switch e.State {
	case "CHECKING":
		return "RESULT_UNKNOWN"
	case "BLOCKED":
		return "BLOCKED"
	case "READY":
		return stage
	default:
		return ""
	}
}

// rosterApproval 只读当前修订本步骤的有效任务，不能把尚未提交或已退回计入。
func rosterApproval(v *ent.HcmPerDocket, r *ent.HcmRevision, a *ent.HcmTask) string {
	if a == nil || r.CurrentStep == nil || *r.CurrentStep != a.StepNo || a.Generation <= 0 || v.Stage != r.ApprovalState {
		return ""
	}
	if v.Stage == "PENDING" && a.State == "OPEN" {
		return "APPROVING"
	}
	if v.Stage == "BLOCKED" && a.State == "BLOCKED" {
		return "APPROVAL_BLOCKED"
	}
	return ""
}

// rosterArrival 与 0063 的原入职步骤同步，改期只改变进度，不能提前生成正式任职。
func rosterArrival(stage string) string {
	switch stage {
	case "ARRIVAL_PLAN", "ARRIVAL", "DATE_APPROVED", "DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return "PENDING_ARRIVAL"
	case "ARRIVAL_LOCKED":
		return "BLOCKED"
	case "DATE_PENDING", "DATE_APPROVING":
		return "RESCHEDULING"
	case "DATE_FAILED", "DATE_BLOCKED":
		return "RESCHEDULE_BLOCKED"
	case "FAILED":
		return "FAILED"
	default:
		return ""
	}
}
