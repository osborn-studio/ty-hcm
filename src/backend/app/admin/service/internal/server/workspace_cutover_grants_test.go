package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantdiff"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// effective 从同一时点、同一账套展开所有当前人员权限，保留来源及绑定标识。
func (p *workPair) effective(t *testing.T, at time.Time) []grantdiff.Entry {
	t.Helper()
	k := scopeproof.Key{TenantID: 1, BookID: 1, UserID: 1, MembershipID: 1, Epoch: 1, At: at}
	team, err := scopeproof.TeamAt(t.Context(), p.db.Client, k)
	ensure(t, err)
	var out []grantdiff.Entry
	for _, m := range team.Members {
		for _, r := range m.Rows {
			out = append(out, grantdiff.Entry{TenantID: k.TenantID, MemberID: m.MembershipID, BindingID: m.BindingID, Row: r})
		}
	}
	return out
}

// TestWorkspaceCutoverGrants 在同一时间点重放撤权，防止过期时间变化掩盖旧副本复活授权。
func TestWorkspaceCutoverGrants(t *testing.T) {
	p := workSetup(t)
	at := time.Now().Add(time.Minute)
	old := p.effective(t, at)
	p.removeWork(t, p.handlerID, "approve")
	current := p.effective(t, at)
	revoked, err := grantdiff.Compare(old, current)
	ensure(t, err)
	if len(old) != 8 || len(revoked.Added) != 0 || len(revoked.Removed) != 1 || revoked.Removed[0].Row.ItemID != "org.approve" {
		t.Fatalf("撤权范围有误，原有 %d，增加 %d，减少 %d", len(old), len(revoked.Added), len(revoked.Removed))
	}
	stale, err := grantdiff.Compare(current, old)
	ensure(t, err)
	if len(stale.Added) != 1 || stale.Added[0] != revoked.Removed[0] || len(stale.Removed) != 0 {
		t.Fatal("旧备份会恢复已撤审批权，必须阻断")
	}
	p.cutoverState(t, true)
}

// TestWorkspaceCutoverProof 受理事件版本错位时，不得将其他指令或修订清为已处理。
func TestWorkspaceCutoverProof(t *testing.T) {
	p := workSetup(t)
	r := p.approve(t, p.submit(t))
	p.breakExecution()
	workConfirm(t, p.owner, workStep(r, "DISPATCH"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	ev := p.db.Client.HcmEvent.Query().Where(hcmevent.EventCode("WF_DISPATCH")).OnlyX(ctx)
	p.db.Client.HcmEvent.UpdateOne(ev).SetNewVersion(99).ExecX(ctx)
	q := workStep(workInspect(t, p.owner, r), "CHECK")
	q["proof"] = p.owner.call(t, workflowRoot+"preview", q, 200)["proof"]
	p.owner.call(t, workflowRoot+"change", q, 409)
	if workInspect(t, p.owner, r)["execution"] != "CHECKING" {
		t.Fatal("缺少绑定原指令的证据仍被核销")
	}
	p.cutoverState(t, false)
}
