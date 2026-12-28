// 跨日恢复按选中的授权来源同时核实委托人及受托人。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0052DelegateScope 经办与受托人均有两店，审批前单撤委托人乙店。
func TestPER0052DelegateScope(t *testing.T) {
	a := setupTermCatalog(t, func(items []object) []object {
		items[0]["objects"].([]object)[1]["key"] = "4002"
		return exitCatalog52(items)
	})
	a.day = a.day.AddDate(0, 0, 2)
	c := approvedExit0017(t, a)
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	(&transferEnv{termEnv: a}).receivingOrg(t)
	c.otherStore52(t)
	c.scopeGrants52(t)
	sent := approvalConfirm(t, c.reader, c.change52("CANCEL_EXIT"))
	// 送审时未到截止，审批前才需要恢复。
	c.pastDue52(t)
	approvalConfirm(t, c.reader, approvalAction(sent, "RECHECK_EXIT"))
	c.revokePrincipal52(t, sent)
}

// otherStore52 同一工作下的乙店在职兼岗也在恢复范围内。
func (a *closing0017) otherStore52(t *testing.T) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerSegment.Query().OnlyX(ctx)
	db.HcmPerSegment.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).SetEmploymentID(p.EmploymentID).
		SetKind("PART_TIME").SetSegmentNo("other-store").SetOrgID(4002).SetWorksiteKey("other-store").SetSiteZone(p.SiteZone).SetPositionKey("post2").
		SetShareKey("extra").SetFte("0.25").SetQuotaKey("extra-Q").SetOccupancyKey("extra-O").SetPayGroup(p.PayGroup).SetPayorKey(p.PayorKey).
		SetCurrency(p.Currency).SetProofRef("extra-proof").SetValidFrom(p.ValidFrom).SetValidUntil(a.day.AddDate(0, 0, 5)).ExecX(ctx)
}

// scopeGrants52 只有原店的委托任务，双方的业务许可分别覆盖两店。
func (a *closing0017) scopeGrants52(t *testing.T) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := float64(db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx))
	g := transferEnv{termEnv: a.termEnv}
	perDirect(t, a.fixture, a.userID, "cancel_exit")
	perDirect(t, a.fixture, agent, "exit_approve")
	g.transferGrant(t, a.userID, "cancel_exit", "b")
	g.transferGrant(t, a.account, "exit_approve", "b")
	g.transferGrant(t, agent, "exit_approve", "b")
	a.approveDelegate(t, "a").Update().SetValidUntil(time.Now().AddDate(0, 0, 6)).ExecX(ctx)
	db.HcmDirectGrant.Update().SetValidUntil(time.Now().AddDate(0, 0, 7)).SetDateTo(a.day.AddDate(0, 0, 7)).AddVersion(1).ExecX(ctx)
}

// pastDue52 经办已经提出后旧截止到期，实际收权按原意图办理。
func (a *closing0017) pastDue52(t *testing.T) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDelivery.Query().OnlyX(ctx)
	db.HcmTenantGuard.Intercept(exitClock51(d.NextAt.Add(time.Minute)))
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: d, at: d.NextAt.Add(time.Minute)})
}

// revokePrincipal52 唯一变化是委托人乙店授权截止日，新旧预览都不应再能批准。
func (a *closing0017) revokePrincipal52(t *testing.T, sent object) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := pendingAction(t, a.officer, approvalAction(sent, "APPROVE"))
	row := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_approve"), hcmdirectgrant.ObjectID("b")).Order(ent.Asc(hcmdirectgrant.FieldID)).FirstX(ctx)
	row.Update().SetDateTo(a.day.AddDate(0, 0, -1)).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	a.officer.call(t, approvalPath+"change", old, 403)
	row.Update().SetDateTo(a.day.AddDate(0, 0, 5)).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.officer, approvalAction(sent, "APPROVE"))
	// 恢复范围后，批准依据须留下三方绑定。
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.EventKeyHasPrefix("EXIT_CHANGE-")).OnlyX(ctx)
	var proof struct {
		Principal, Approver, Submitter flow.Actor
		Authority                      string
	}
	ensure(t, json.Unmarshal(ev.Basis, &proof))
	if proof.Principal.PersonKey != "m2" || proof.Approver.PersonKey != "m3" || proof.Principal.BindingID == 0 || proof.Submitter.BindingID == proof.Principal.BindingID || proof.Authority == "" {
		t.Fatal("未保留原代理双方与权限依据")
	}
}
