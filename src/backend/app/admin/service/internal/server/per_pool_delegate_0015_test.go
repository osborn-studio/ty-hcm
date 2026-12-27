// 代理原件、历史双方回避和同一步失效重派。
package server_test

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// poolCatalog0015 为独立处置和审批退回单独授权，不借用旧入职处理权。
func poolCatalog0015(items []object) []object {
	items = termItems(items)
	for _, name := range []string{"recover", "exception_return", "return"} {
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		items = append(items, object{"id": "per.term_" + name, "resource": "personnel", "action": "term_" + name,
			"name": "异动" + name, "objects": items[0]["objects"], "profile": approvalProfile(name, fields)})
	}
	return items
}

// TestPER0015DelegateRecovery 原委托过期，按原规则另有合格人时不能暂停，理由必填。
func TestPER0015DelegateRecovery(t *testing.T) {
	a := setupTermCatalog(t, poolCatalog0015)
	agent := a.approvalAgent(t, "term_approve", "term_recover", "term_exception_return")
	delegate := a.approveDelegate(t, "a")
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	old := poolPending0015(t, agent, out)
	expireWorkDelegation(t, delegate, false)
	// 不能仅凭另一份有效资格更换已派发来源。
	agent.call(t, approvalPath+"change", old, 403)
	agent.call(t, approvalPath+"preview", approvalAction(out, "SUSPEND"), 403)
	q := approvalAction(out, "REASSIGN")
	agent.call(t, approvalPath+"preview", q, 400)
	q["reason"] = "原代理到期，按冻结规则重新派发"
	next := approvalConfirm(t, agent, q)
	agent.call(t, approvalPath+"change", old, 409)
	checkReassignment0015(t, a, d, next)
}

// checkReassignment0015 未重走送审，不创建第二笔执行。
func checkReassignment0015(t *testing.T, a *termEnv, d *ent.HcmPerDocket, out object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	prev := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.Generation(1)).OnlyX(ctx)
	row := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.Generation(2)).OnlyX(ctx)
	if prev.ClosedAt == nil || prev.PrincipalKey == nil || *prev.PrincipalKey != "m2" || prev.ActorKey != "m3" || row.ActorKey != "m2" || row.ClosedAt != nil || row.PrincipalKey != nil {
		t.Fatal("换代未保留旧委托或未按原规则分派")
	}
	q := approvalAction(out, "APPROVE")
	approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	if db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(ctx) != 2 ||
		db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx) != 1 {
		t.Fatal("重试多派或执行不唯一")
	}
}

// TestPER0015DelegateReplay 取真实委托编号和版本，回查不能回落个人授权。
func TestPER0015DelegateReplay(t *testing.T) {
	a := termsSetup(t)
	agent := a.approvalAgent(t, "term_approve")
	deleg := a.approveDelegate(t, "a")
	a.publishTerms(t)
	draft, _ := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := poolPending0015(t, agent, out)
	agent.call(t, approvalPath+"change", q, 200)
	// 重复提交相同签署，确认原命令仍绑定同一份代理依据。
	agent.call(t, approvalPath+"change", q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerTaskPool.Query().OnlyX(ctx)
	if row.SourceKey != fmt.Sprintf("delegate:%d:%d", deleg.ID, deleg.Version) {
		t.Fatal("代理未绑定委托编号和版本")
	}
	expireWorkDelegation(t, deleg, false)
	agent.call(t, approvalPath+"change", q, 403)
}

// history0015 模拟曾任经办人及其被代理人，角色双方沿用真实成员和绑定。
func history0015(t *testing.T, a *termEnv, d *ent.HcmPerDocket, deleg *ent.HcmDelegation) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	command := db.HcmCommand.Query().Order(ent.Desc(hcmcommand.FieldID)).FirstX(ctx)
	db.HcmPerInvolvement.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).
		SetRevisionID(d.RevisionID).SetRootCaseID(d.RootCaseID).SetCommandID(command.ID).SetRoleCode("TAKEOVER").
		SetMemberID(deleg.DelegateMemberID).SetBindingID(deleg.DelegateBindingID).SetActorKey("m3").SetPrincipalKey("m2").
		SetRoleMemberID(deleg.DelegateMemberID).SetRoleBindingID(deleg.DelegateBindingID).SetRolePersonKey("m3").
		SetRolePrincipalKey("m2").SetOwnerEpoch(1).SetBasisDigest(d.BasisDigest).SaveX(ctx)
}

// TestPER0015History 曾经办的实际人及代理人都不能在同根审批，重新成为本人也不能审批。
func TestPER0015History(t *testing.T) {
	a := termsSetup(t)
	a.approvalAgent(t, "term_approve")
	deleg := a.approveDelegate(t, "a")
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	history0015(t, a, d, deleg)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	expireWorkDelegation(t, deleg, false)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
}
