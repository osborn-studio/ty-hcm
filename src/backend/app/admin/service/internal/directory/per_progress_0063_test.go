// 工作台直接消费第 2 批的原单、当前经办及原任务池，界面不传资格。
package directory

import (
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// progress63 旧经办移交后，原待办尚有一位受托人。
func progress63() (*approvalTicket, *api.WorkItem) {
	w := &workSession{Editor: roles.Editor{Actor: roles.Actor{TenantID: 1, BookID: 2}}, me: &scopeproof.Colleague{Person: "核对", MembershipID: 3, BindingID: 4}}
	base := &ticket{workSession: w, record: &ent.HcmCase{ID: 5, TenantID: 1, BookID: 2, BusinessCode: "PER"}, row: &ent.HcmRevision{ID: 6, TenantID: 1, BookID: 2, CaseID: 5}}
	base.Value = flow.Revision{Number: 1, Version: 3, State: "PENDING", Generation: 1, Step: 1}
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 5, RevisionID: 6, OwnerMember: 7, OwnerBindingID: 8, SubjectKey: "本人", Stage: "SUBMIT", Kind: "ENTRY"}
	owner := flow.Actor{MemberID: 7, BindingID: 8, PersonKey: "接手"}
	o := &caseOwners{docket: d, assigned: map[int64]flow.Actor{8: owner}, people: map[string]bool{"原经办": true, "接手": true}}
	c := flow.Candidate{Assignee: workActor(w.me), Principal: flow.Actor{MemberID: 11, BindingID: 12, PersonKey: "原审批人"}, Delegation: &flow.Delegation{}}
	p := &personnelTaskPool{live: true, fresh: true, task: &ent.HcmTask{State: "OPEN", Generation: 1, StepNo: 1}, chosen: &poolAssignment{PoolSource: flow.PoolSource{Candidate: c, ViewSet: "已核范围"}}}
	t := &approvalTicket{ticket: base, owners: o, pool: p}
	item := &api.WorkItem{Business: "PER", CaseId: 5, Revision: 1, Version: 3, State: "PENDING", Generation: 1, Step: 1, Actions: []string{"APPROVE", "RETURN"}}
	return t, item
}

// TestPER0063Source 原池有人不重派，委托人属于历任经办别名时不显示。
func TestPER0063Source(t *testing.T) {
	a, i := progress63()
	p, ok := deskProgress(a, i)
	if !ok || !slices.Equal(p.Actions, []string{"APPROVE", "RETURN"}) || p.ActingFor != "原审批人" {
		t.Fatal("委托来源错误", p)
	}
	a.aliases = map[string]string{"原审批人": "原经办"}
	if _, ok = deskProgress(a, i); ok {
		t.Fatal("历任经办回避失效")
	}
	a.aliases = nil
	a.owners.docket.OwnerBindingID = 18
	if _, ok = deskProgress(a, i); ok {
		t.Fatal("接手失效")
	}
}

// TestPER0063Scope 组织任务、其他代次及失效员工身份均不从管理工作台返回。
func TestPER0063Scope(t *testing.T) {
	a, i := progress63()
	i.Business = "ORG"
	if _, ok := deskProgress(a, i); ok {
		t.Fatal("混入组织任务")
	}
	// 恢复业务类别后，再模拟待办代次已被替换。
	i.Business = "PER"
	i.Generation++
	if _, ok := deskProgress(a, i); ok {
		t.Fatal("借用上一代来源")
	}
	i.Generation--
	a.aliases = map[string]string{"核对": "本人"}
	if _, ok := deskProgress(a, i); ok {
		t.Fatal("本人查看核对")
	}
}

// TestPER0063Recovery 重查结果决定重新指派或终止，结果待核仅保留原号查询。
func TestPER0063Recovery(t *testing.T) {
	a, i := progress63()
	a.pool.live, a.pool.chosen = false, nil
	i.State, a.Value.State = "BLOCKED", "BLOCKED"
	a.pool.task.State = "BLOCKED"
	i.Actions = []string{"REASSIGN", "EXCEPTION_RETURN"}
	// 先有新来源，再移除新来源，分别核对可用的补救动作。
	p, ok := deskProgress(a, i)
	if !ok || !slices.Equal(p.Actions, []string{"REASSIGN"}) {
		t.Fatal("有新来源", p)
	}
	a.pool.fresh = false
	p, ok = deskProgress(a, i)
	if !ok || !slices.Equal(p.Actions, []string{"EXCEPTION_RETURN"}) {
		t.Fatal("无新来源", p)
	}
	unknown63(t, a, i)
}

// unknown63 原执行结果无法确定时只保留回查动作。
func unknown63(t *testing.T, a *approvalTicket, i *api.WorkItem) {
	t.Helper()
	i.Execution, i.Actions = "CHECKING", []string{"CHECK", "TERMINATE"}
	i.State, a.Value.State = "APPROVED", "APPROVED"
	a.owners.docket.Stage = "ARRIVAL"
	p, ok := deskProgress(a, i)
	if !ok || !slices.Equal(p.Actions, []string{"QUERY"}) {
		t.Fatal("提交未明", p)
	}
}
