// 离职清退逐条核对同一授权的独立来源与已指派的代理待办。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERExitFutureLoan 预定支援仍在时不允许倒签离职静默截断。
func TestPERExitFutureLoan(t *testing.T) {
	a := setupTransferItems(t, true, func(rows []object) []object { return addExitItems(loanItems(rows)) })
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.userID, "exit", "a")
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "secondment", store)
		a.transferGrant(t, a.account, "secondment_approve", store)
	}
	a.call(t, loanPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.loanApply(t, a.loanSpec(t))
	// 离职截止早于已批准支援，要求先处理冲突。
	a.day = a.day.AddDate(0, 0, -1)
	a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 409)
	if a.db.Client.HcmPerSegment.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 2 {
		t.Fatal("误关闭支援")
	}
}

// TestPERExitShared 两份有效关系共同提供同一许可时，仅结束离职关系对应的来源。
func TestPERExitShared(t *testing.T) {
	a := exitSetup(t)
	a.exitOther(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.roster")).OnlyX(ctx)
	a.exitLink(t, "DIRECT_GRANT", grant.ID)
	link := db.HcmPerAccessLink.Query().OnlyX(ctx)
	other := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(ctx)
	// 另一份授权依据仍在有效期。
	independent := db.HcmPerAccessLink.Create().SetTenantID(link.TenantID).SetBookID(link.BookID).SetEmploymentID(other.ID).
		SetKind(link.Kind).SetGrantRowID(grant.ID).SetCommandID(link.CommandID).SetProofRef("co2-authority").SaveX(ctx)
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	if approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("离职未生效")
	}
	if db.HcmPerAccessLink.GetX(ctx, link.ID).EndedAt == nil || db.HcmPerAccessLink.GetX(ctx, independent.ID).EndedAt != nil || db.HcmDirectGrant.GetX(ctx, grant.ID).RevokedAt != nil {
		t.Fatal("独立资格丢失或来源未结束")
	}
	a.verifyOtherRoster(t, other.EmploymentNo)
}

// verifyOtherRoster 当日只剩第二雇佣，读权限仍可使用。
func (a *termEnv) verifyOtherRoster(t *testing.T, no string) {
	t.Helper()
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": a.day.Format("2006-01-02")}))
	if row["employmentNo"] != no {
		t.Fatal("离职后名册显示错误雇佣")
	}
}

// pendingOther 在离职执行前由同一代理人取得另一笔独立入职的操作票据。
func (a *termEnv) pendingOther(t *testing.T) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	raw := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx).Spec
	var spec object
	ensure(t, json.Unmarshal(raw, &spec))
	secondOrigin(t, a.approvalEnv, "co1")
	spec["sourceKey"] = "row-b"
	saved := freeEntry(t, a.approvalEnv, spec, "unit2")
	return approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
}

// TestPERExitDelegation 旧票据与旧身份均须失效，失权待办只能走正式异常处理。
func TestPERExitDelegation(t *testing.T) {
	a := exitSetup(t)
	agent := a.approvalAgent(t, "approve", "exit_approve", "recover")
	d := a.approveDelegate(t, "a")
	a.exitLink(t, "DELEGATION", d.ID)
	pending := a.pendingOther(t)
	old := pendingAction(t, agent, approvalAction(pending, "APPROVE"))
	a.checker = agent
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	if approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("未清退委托")
	}
	// 重新登录也不能沿用旧委托。处置权限来自其他独立依据。
	agent.call(t, approvalPath+"change", old, 401)
	fresh := perLoginHTTP(t, a.fixture, agent.login)
	fresh.call(t, approvalPath+"change", old, 403)
	if approvalConfirm(t, fresh, approvalAction(pending, "SUSPEND"))["state"] != "BLOCKED" {
		t.Fatal("待办未转受阻")
	}
}
