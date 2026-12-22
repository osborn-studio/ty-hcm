// 独立审批迁移只输出任务、预占和待执行信号，不产生持久化副作用。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
)

// approvalActor 构造已核验的合成操作者。
func approvalActor(id uint32, key string) flow.Actor {
	return flow.Actor{MemberID: id, BindingID: int64(id), PersonKey: key}
}

// approvalDraft 构造可受理的人事草稿。
func approvalDraft() flow.Revision {
	return flow.Revision{Number: 1, Version: 1, State: "DRAFT", Owner: approvalActor(1, "owner")}
}

// approvalDecision 构造版本和代次与当前修订一致的命令。
func approvalDecision(r flow.Revision, action string, actor flow.Actor) flow.Decision {
	return flow.Decision{Action: action, Actor: actor, Authorized: true, Number: r.Number, ExpectedVersion: r.Version, Generation: r.Generation}
}

// approvalRoute 构造唯一且独立的实时审批候选。
func approvalRoute(actor flow.Actor) flow.Resolution {
	candidate := flow.Candidate{Principal: actor, Assignee: actor, PrincipalAllowed: true, AssigneeAllowed: true}
	return flow.Resolution{TenantID: 1, BookID: 1, BusinessCode: "PER_ENTRY", NodeCode: "ENTRY", ScopeKey: "STORE-1", At: time.Unix(100, 0), Candidates: []flow.Candidate{candidate}}
}

// approvalSubmit 构造预览一致且材料完整的送审命令。
func approvalSubmit(r flow.Revision) flow.Decision {
	basis := flow.Basis{RuleID: 1, Steps: 1, Digest: "frozen", EffectiveAt: time.Unix(200, 0)}
	c := approvalDecision(r, "SUBMIT", r.Owner)
	c.Complete, c.Preview, c.Current, c.Next = true, basis, basis, approvalRoute(approvalActor(2, "reviewer"))
	return c
}

// TestPERApprovalSubmitHoldSeat 合法送审只在实时预占政策开启时持有名额。
func TestPERApprovalSubmitHoldSeat(t *testing.T) {
	r := approvalDraft()
	got, err := MoveApproval(r, approvalSubmit(r), true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Next.State != "PENDING" || !got.OpenTask || !got.HoldSeat {
		t.Fatalf("送审信号不正确: %+v", got)
	}
	if got.CloseTask || got.ReleaseSeat || got.Ready {
		t.Fatalf("送审产生多余信号: %+v", got)
	}
}

// TestPERApprovalUnresolvedFirstNode 首节点解析失败不得受理或留下任何动作信号。
func TestPERApprovalUnresolvedFirstNode(t *testing.T) {
	r := approvalDraft()
	c := approvalSubmit(r)
	c.Next.Candidates = nil
	got, err := MoveApproval(r, c, true)
	if err != flow.ErrNoApprover {
		t.Fatalf("首节点错误不正确: %v", err)
	}
	if got != (ApprovalMove{}) {
		t.Fatalf("解析失败仍有受理结果: %+v", got)
	}
}

// approvalPending 构造具有一级冻结规则的在途审批。
func approvalPending() flow.Revision {
	owner := approvalActor(1, "owner")
	basis := flow.Basis{RuleID: 1, Steps: 1, Digest: "frozen", EffectiveAt: time.Unix(200, 0)}
	return flow.Revision{Number: 1, Version: 2, State: "PENDING", Owner: owner, Submitter: owner, Frozen: basis, Step: 1, Generation: 1, Assignee: approvalActor(2, "reviewer")}
}

// TestPERApprovalStaleGeneration 旧代次即使身份和权限有效也不得审批。
func TestPERApprovalStaleGeneration(t *testing.T) {
	r := approvalPending()
	c := approvalDecision(r, "APPROVE", r.Assignee)
	c.Route, c.Generation = approvalRoute(r.Assignee), r.Generation-1
	got, err := MoveApproval(r, c, true)
	if err != flow.ErrConflict {
		t.Fatalf("旧代次未被拒绝: %v", err)
	}
	if got != (ApprovalMove{}) {
		t.Fatalf("旧代次产生动作: %+v", got)
	}
}

// TestPERApprovalWithoutReservePolicy 无预占政策只开放任务，不提前持有名额。
func TestPERApprovalWithoutReservePolicy(t *testing.T) {
	r := approvalDraft()
	got, err := MoveApproval(r, approvalSubmit(r), false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Next.State != "PENDING" || !got.OpenTask || got.HoldSeat {
		t.Fatalf("无预占政策信号不正确: %+v", got)
	}
}

// TestPERApprovalWithdraw 撤回关闭原待办，并只发出本修订预占释放信号。
func TestPERApprovalWithdraw(t *testing.T) {
	r := approvalPending()
	got, err := MoveApproval(r, approvalDecision(r, "WITHDRAW", r.Submitter), true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Next.State != "WITHDRAWN" || !got.CloseTask || !got.ReleaseSeat {
		t.Fatalf("撤回信号不正确: %+v", got)
	}
	if got.OpenTask || got.HoldSeat || got.Ready {
		t.Fatalf("撤回产生多余信号: %+v", got)
	}
}

// TestPERApprovalReturnAndRevise 退回释放预占，重送只创建没有动作信号的新草稿。
func TestPERApprovalReturnAndRevise(t *testing.T) {
	r := approvalPending()
	c := approvalDecision(r, "RETURN", r.Assignee)
	c.Route, c.Reason = approvalRoute(r.Assignee), "材料需更正"
	got, err := MoveApproval(r, c, true)
	if err != nil || got.Next.State != "RETURNED" || !got.CloseTask || !got.ReleaseSeat {
		t.Fatalf("退回结果不正确: %+v, %v", got, err)
	}
	// 新修订不得继承已关闭的待办。
	next, err := MoveApproval(got.Next, approvalDecision(got.Next, "REVISE", r.Owner), true)
	if err != nil || next.Next.State != "DRAFT" || next.Next.Number != r.Number+1 {
		t.Fatalf("重送未建立新草稿: %+v, %v", next, err)
	}
	if next.CloseTask || next.OpenTask || next.HoldSeat || next.ReleaseSeat || next.Ready {
		t.Fatalf("重送产生多余信号: %+v", next)
	}
}

// TestPERApprovalSuspend 审批受阻关闭原待办，但不开放任务或释放预占。
func TestPERApprovalSuspend(t *testing.T) {
	r := approvalPending()
	c := approvalDecision(r, "SUSPEND", r.Owner)
	c.Route = approvalRoute(r.Assignee)
	c.Route.Candidates = nil
	got, err := MoveApproval(r, c, true)
	if err != nil || got.Next.State != "BLOCKED" || !got.CloseTask {
		t.Fatalf("受阻结果不正确: %+v, %v", got, err)
	}
	if got.OpenTask || got.HoldSeat || got.ReleaseSeat || got.Ready {
		t.Fatalf("受阻产生多余信号: %+v", got)
	}
}

// approvalBlocked 构造可沿原冻结节点重派的受阻修订。
func approvalBlocked() flow.Revision {
	r := approvalPending()
	r.Version, r.State, r.Assignee, r.IssueCode = 3, "BLOCKED", flow.Actor{}, "FLOW_NO_APPROVER"
	return r
}

// TestPERApprovalReassign 重派只新增当前节点的新代次待办。
func TestPERApprovalReassign(t *testing.T) {
	r := approvalBlocked()
	c := approvalDecision(r, "REASSIGN", r.Owner)
	c.Next = approvalRoute(approvalActor(3, "successor"))
	got, err := MoveApproval(r, c, true)
	if err != nil || got.Next.State != "PENDING" || got.Next.Generation != r.Generation+1 || !got.OpenTask {
		t.Fatalf("重派结果不正确: %+v, %v", got, err)
	}
	if got.CloseTask || got.HoldSeat || got.ReleaseSeat || got.Ready {
		t.Fatalf("重派产生多余信号: %+v", got)
	}
}

// TestPERApprovalFinalApprovalReady 终审只关闭待办并准备执行，生效前不得取得实占。
func TestPERApprovalFinalApprovalReady(t *testing.T) {
	r := approvalPending()
	c := approvalDecision(r, "APPROVE", r.Assignee)
	c.Route = approvalRoute(r.Assignee)
	got, err := MoveApproval(r, c, true)
	if err != nil || got.Next.State != "APPROVED" || !got.CloseTask || !got.Ready {
		t.Fatalf("终审结果不正确: %+v, %v", got, err)
	}
	if got.OpenTask || got.HoldSeat || got.ReleaseSeat {
		t.Fatalf("终审在生效前产生占用动作: %+v", got)
	}
}
