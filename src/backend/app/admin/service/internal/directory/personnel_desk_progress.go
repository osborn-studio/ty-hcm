// 0063 工作台明细只消费统一工作流在本次会话中刚核实的可见项。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	arrival "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CurrentDeskProgress 仅供管理端工作台查询当前单据。动作仍由原审批或执行入口独立办理。
func CurrentDeskProgress(ctx context.Context, w Workflow, id int64) (per.DeskProgress, error) {
	if id < 1 {
		return per.DeskProgress{}, roles.ErrInvalid
	}
	var out per.DeskProgress
	err := w.runPERAction(ctx, id, false, func(x *workSession) error {
		var e error
		out, e = x.visibleProgress(w, id)
		return e
	})
	if err != nil {
		return per.DeskProgress{}, err
	}
	return out, nil
}

// visibleProgress 从本人唯一可见的审批项取进度，不可定位或没有可见内容都隐藏原单。
func (x *workSession) visibleProgress(w Workflow, id int64) (per.DeskProgress, error) {
	all, e := x.approvalTickets(id)
	if e != nil {
		return per.DeskProgress{}, e
	}
	if len(all) != 1 {
		return per.DeskProgress{}, roles.ErrNotFound
	}
	// 只把当前会话能看到的动作交给进度计算。
	t := all[0]
	item := t.approvalItem()
	if item == nil {
		return per.DeskProgress{}, roles.ErrNotFound
	}
	w.legacyActions(t, item)
	t.previewDeskSubmit(w, item)
	t.stageActions(w, item)
	return t.storedProgress(item)
}

// previewDeskSubmit 旧审批列表只列已送审任务，登记单的送审按钮另以同一锁内的只读预览为准。
func (t *approvalTicket) previewDeskSubmit(w Workflow, item *api.WorkItem) {
	if !item.Mine || item.State != "DRAFT" || !deskCurrent(t, item) || w.restrictLegacy(t, "SUBMIT") {
		return
	}
	d := t.owners.docket
	if d.Kind != "ENTRY" || t.verificationStep(d) != "VERIFY" {
		return
	}
	// 复用原入口的经办、同名、资料、预留和候选核对，不签发凭据也不保存命令。
	q := &api.PersonnelApprovalAction{Action: "SUBMIT", CaseId: fmt.Sprint(item.CaseId), RevisionNo: fmt.Sprint(item.Revision), ExpectedVersion: fmt.Sprint(item.Version), Generation: item.Generation}
	if _, err := t.respond(q, false, false); err == nil {
		item.Actions = append(item.Actions, "SUBMIT")
	}
}

// storedProgress 仅在已授权的单据详情内读取报到事实，列表不逐单查库。
func (t *approvalTicket) storedProgress(item *api.WorkItem) (per.DeskProgress, error) {
	if !deskCurrent(t, item) {
		return per.DeskProgress{}, roles.ErrNotFound
	}
	out, ok := deskProgress(t, item)
	d := t.owners.docket
	if ok && d.Kind == "ENTRY" && item.State == "APPROVED" && item.Execution != "CHECKING" {
		seen, err := t.Tx.HcmPerArrival.Query().Where(arrival.TenantID(d.TenantID), arrival.BookID(d.BookID),
			arrival.CaseID(d.CaseID), arrival.RevisionID(d.RevisionID), arrival.Kind("REPORT")).Exist(t.ctx)
		if err != nil {
			return per.DeskProgress{}, err
		}
		// 已报到即使后续亲验受阻也不得展示未到操作。
		if seen {
			out, ok = deskFacts(t, item, true)
		}
	}
	if !ok {
		return per.DeskProgress{}, roles.ErrNotFound
	}
	return out, nil
}

// deskProgress 不把旧单、组织任务或历史受理投影成新的已授权工作。
func deskProgress(t *approvalTicket, item *api.WorkItem) (per.DeskProgress, bool) {
	if !deskCurrent(t, item) {
		return per.DeskProgress{}, false
	}
	return deskFacts(t, item, false)
}

// deskFacts 待办、报到与实际批准进度均来自同一修订。
func deskFacts(t *approvalTicket, item *api.WorkItem, reported bool) (per.DeskProgress, bool) {
	d := t.owners.docket
	q := per.DeskCase{Tenant: d.TenantID, Business: item.Business, Kind: d.Kind, Subject: t.partyRoot(d.SubjectKey), Stage: d.Stage, ByHR: d.FillMode == "PROXY", Reported: reported}
	// 待审或受阻的原单须有相同代次和步骤的真实任务池。
	if item.State == "PENDING" || item.State == "BLOCKED" {
		if t.pool == nil || t.pool.task == nil || t.pool.task.Generation != item.Generation || t.pool.task.StepNo != item.Step {
			return per.DeskProgress{}, false
		}
		if item.State == "PENDING" && t.pool.task.State != "OPEN" || item.State == "BLOCKED" && t.pool.task.State != "BLOCKED" {
			return per.DeskProgress{}, false
		}
		q.Stage = item.State
		q.Pool.Checked = true
		// 当前可办与可补入的人选分别决定进度提示。
		if t.pool.live {
			q.Pool.Live = 1
		}
		if t.pool.fresh {
			q.Pool.New = 1
		}
	}
	q.Unknown = item.Execution == "CHECKING"
	return q.Progress(deskAccess(t, item))
}

// deskCurrent 以当前经办代次核对修订归属，原提交人不自动继承接手人权限。
func deskCurrent(t *approvalTicket, i *api.WorkItem) bool {
	if t == nil || t.ticket == nil || t.workSession == nil || t.me == nil || t.record == nil || t.row == nil || t.owners == nil || t.owners.docket == nil || i == nil {
		return false
	}
	_, ok := t.currentHandler()
	v := t.Value
	return ok && sameDeskCase(t, i) && i.Revision == v.Number && i.Version == v.Version &&
		i.Generation == v.Generation && i.Step == v.Step && i.State == v.State
}

// sameDeskCase 核对登记、原单、修订与待办在同企业同账套对应同一人事单据。
func sameDeskCase(t *approvalTicket, i *api.WorkItem) bool {
	d, c, r := t.owners.docket, t.record, t.row
	return i.Business == "PER" && c.BusinessCode == "PER" && d.SubjectKey != "" &&
		d.TenantID == int64(t.Actor.TenantID) && c.TenantID == d.TenantID && r.TenantID == c.TenantID &&
		d.BookID == t.Actor.BookID && c.BookID == d.BookID && r.BookID == c.BookID &&
		i.CaseId == c.ID && d.CaseID == c.ID && r.CaseID == c.ID
}

// deskAccess 经办移交、实名绑定和代理双方均按同一份池来源判断，不直接向界面传来源键。
func deskAccess(t *approvalTicket, i *api.WorkItem) per.DeskAccess {
	v := per.DeskAccess{Tenant: int64(t.Actor.TenantID), Root: t.partyRoot(t.me.Person), Current: true, Direct: true, Allowed: i.Actions}
	if i.Execution == "CHECKING" && slices.Contains(i.Actions, "CHECK") {
		v.Allowed = []string{"QUERY"}
	}
	if t.pool == nil || t.pool.chosen == nil || !t.pool.live {
		return v
	}
	// 代理双方都要核历任经办回避，防止接手后借委托绕过。
	c := t.pool.chosen.Candidate
	if c.Assignee != workActor(t.me) || t.owners.excluded(c.Assignee.PersonKey, t.aliases) || t.owners.excluded(c.Principal.PersonKey, t.aliases) {
		return per.DeskAccess{}
	}
	if c.Delegation != nil {
		v.Direct = false
		v.Principal = t.partyRoot(c.Principal.PersonKey)
	}
	return v
}
