// 同店换公司在批准后仍须复核双方的独立执行和处置许可。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// companyControls17 取消、独立确认和异常终止分别发放，不能从执行权推导。
func companyControls17(execute object) []object {
	var items []object
	for _, action := range []string{"transfer_cancel", "transfer_cancel_confirm", "transfer_terminate"} {
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "调动" + action,
			"objects": execute["objects"], "profile": execute["profile"]})
	}
	return items
}

// companyControl17 保留实际审批回执、处置人及只撤销目标公司的原授权。
type companyControl17 struct {
	*transferEnv
	ready   object   // 一步终审结果。
	actor   *fixture // 发起本次操作的登录人。
	actorID any      // 直接授权的账号编号。
	grant   object   // 相应动作的目标公司授权。
}

// TestPER0017CompanyControl 先取得有效预览，保留店及原公司授权，再撤去目标授权。
func TestPER0017CompanyControl(t *testing.T) {
	for _, action := range []string{"DISPATCH", "CHECK", "BLOCK", "RESTORE", "CANCEL", "CONFIRM_CANCEL", "TERMINATE"} {
		t.Run(action, func(t *testing.T) {
			a := companyApproved17(t)
			operator := a.operator(t, action)
			q := pendingAction(t, operator, a.request(t, action))
			revokeEntry(t, a.fixture, a.actorID, a.grant)
			a.denied(t, "change", q)
			// 撤权后重新申请预览也不得继续。
			delete(q, "proof")
			delete(q, "requestId")
			a.denied(t, "preview", q)
		})
	}
}

// companyApproved17 用同店两家公司完成送审、终审。先只给执行人店级授权，便于核对期间锁签发人。
func companyApproved17(t *testing.T) *companyControl17 {
	t.Helper()
	a, _ := readyRoute15(t)
	// 真实调出必须能核到本份工作的原号和独立公司主号。
	originalUse0033(t, a.termEnv)
	a.companyRights15(t, true)
	seedMatrix12(t, a.approvalEnv, "co2")
	a.transferGrant(t, a.account, "transfer_execute", "a")
	draft, _ := a.companyMove15(t)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	approved := approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	reasonVault0016(t, a.checker)
	return &companyControl17{transferEnv: a, ready: approved, actor: a.checker, actorID: a.account}
}

// operator 独立处置人不得兼任取消提出人或登记受阻者。
func (a *companyControl17) operator(t *testing.T, action string) *fixture {
	t.Helper()
	if action == "TERMINATE" || action == "CONFIRM_CANCEL" {
		a.actor = a.approvalAgent(t, "approve")
		reasonVault0016(t, a.actor)
		ctx := viewer.NewSystemViewerContext(t.Context())
		a.actorID = a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	}
	return a.actor
}

// request 仅在实际受阻或待核后才申请相应处置预览。
func (a *companyControl17) request(t *testing.T, action string) object {
	t.Helper()
	switch action {
	case "CANCEL", "CONFIRM_CANCEL":
		return a.cancellation(t, action)
	case "BLOCK", "TERMINATE", "RESTORE":
		return a.blocking(t, action)
	}
	a.grant = a.companies(t, a.account, "transfer_execute")
	if action == "CHECK" {
		return a.failedDispatch17(t)
	}
	return entryAction(a.ready, action)
}

// failedDispatch17 提交派发后，处理方变更审计故障必须保留原尝试。
func (a *companyControl17) failedDispatch17(t *testing.T) object {
	t.Helper()
	before := a.numbers17(t)
	failed := failOnboardAudit(a.approvalEnv)
	got := approvalConfirm(t, a.checker, entryAction(a.ready, "DISPATCH"))
	if !failed.Load() || got["execution"] != "CHECKING" {
		t.Fatal("未形成可回查的派发")
	}
	if a.numbers17(t) != before {
		t.Fatal("审计失败改变了调出或接收工号")
	}
	return entryAction(got, "CHECK")
}

// companies 保留两份完整独立的公司授权，以实际回执撤销目标侧。
func (a *companyControl17) companies(t *testing.T, id any, name string) object {
	t.Helper()
	a.transferGrant(t, id, name, "org-co1")
	return a.transferGrant(t, id, name, "org-co2")
}

// cancellation 首签与复核各自持有独立的店和公司许可。
func (a *companyControl17) cancellation(t *testing.T, action string) object {
	t.Helper()
	a.transferGrant(t, a.account, "transfer_cancel", "a")
	a.grant = a.companies(t, a.account, "transfer_cancel")
	q := cancel0017(a.ready, "CANCEL")
	if action == "CANCEL" {
		return q
	}
	waiting := approvalConfirm(t, a.checker, q)
	a.transferGrant(t, a.actorID, "transfer_cancel_confirm", "a")
	a.grant = a.companies(t, a.actorID, "transfer_cancel_confirm")
	return cancel0017(waiting, action)
}

// blocking 只有真实期间锁阻断后才签署终止或撤锁恢复。
func (a *companyControl17) blocking(t *testing.T, action string) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	a.moveLock15(t, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	a.grant = a.companies(t, a.account, "transfer_execute")
	q := entryAction(a.ready, "BLOCK")
	if action == "BLOCK" {
		return q
	}
	blocked := approvalConfirm(t, a.checker, q)
	// 解锁不能代替撤去的授权。
	if action == "RESTORE" {
		lock := db.HcmPerPeriodLock.Query().OnlyX(ctx)
		db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
		return entryAction(blocked, action)
	}
	a.transferGrant(t, a.actorID, "transfer_terminate", "a")
	a.grant = a.companies(t, a.actorID, "transfer_terminate")
	return endRequest(blocked)
}

// denied 原批准和处置材料全部保留，只增加一条最小拒绝事件。
func (a *companyControl17) denied(t *testing.T, operation string, q object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before, count := a.facts(t), db.HcmEvent.Query().CountX(ctx)
	out := a.actor.call(t, approvalPath+operation, q, 403)
	if out["reason"] != "PER_FORBIDDEN" || a.facts(t) != before || db.HcmEvent.Query().CountX(ctx) != count+1 {
		t.Fatal("目标公司失权后业务发生变化或拒绝事件数错误")
	}
	e := db.HcmEvent.Query().Order(ent.Desc(hcmevent.FieldID)).FirstX(ctx)
	if e.EventCode != "WF_DENIED" || e.Outcome != "DENIED" || e.CommandID != nil || e.ReasonCode == nil || *e.ReasonCode != "WORKFLOW_FORBIDDEN" || string(e.Details) != "{}" {
		t.Fatal("拒绝未单独记录最小事件")
	}
}

// facts 按编号比较本次隔离库的业务记录，包括审批、指令、雇佣和两侧占用。
func (a *companyControl17) facts(t *testing.T) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	_, sum := digestSpec(t, object{
		"commands": db.HcmCommand.Query().Order(ent.Asc("id")).AllX(ctx), "docket": db.HcmPerDocket.Query().OnlyX(ctx),
		"revisions": db.HcmRevision.Query().Order(ent.Asc("id")).AllX(ctx), "executions": db.HcmExecution.Query().Order(ent.Asc("id")).AllX(ctx),
		"instruction": db.HcmPerInstruction.Query().OnlyX(ctx), "decisions": db.HcmPerDecision.Query().Order(ent.Asc("id")).AllX(ctx),
		"evidence": db.HcmPerEvidence.Query().Order(ent.Asc("id")).AllX(ctx), "secrets": db.HcmPerSecret.Query().Order(ent.Asc("id")).AllX(ctx),
		"numbers": a.numbers17(t), "jobs": db.HcmPerEmployment.Query().Order(ent.Asc("id")).AllX(ctx), "seats": db.HcmPerSeat.Query().Order(ent.Asc("id")).AllX(ctx),
		"claims": db.HcmPerClaim.Query().Order(ent.Asc("id")).AllX(ctx), "effects": db.HcmPerEffect.Query().Order(ent.Asc("id")).AllX(ctx),
	})
	return sum
}

// numbers17 失败投递和失权拒绝都不得改变原工作用途或提前产生接收号。
func (a *companyControl17) numbers17(t *testing.T) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	_, sum := digestSpec(t, object{
		"identifiers": db.HcmPerIdentifier.Query().Order(ent.Asc("id")).AllX(ctx),
		"owners":      db.HcmPerStaffOwner.Query().Order(ent.Asc("id")).AllX(ctx),
		"uses":        db.HcmPerStaffUse.Query().Order(ent.Asc("id")).AllX(ctx),
		"holds":       db.HcmPerNumberHold.Query().Order(ent.Asc("id")).AllX(ctx),
	})
	return sum
}
