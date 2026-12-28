// 实际来源变更必须随停权回执同事务留痕，使用已受理的原命令和原事件。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	ch "go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	gb "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
)

// TestPERExitCutAudit 重复领取只记一次链接和授权依据的真实版本，均指回原批准。
func TestPERExitCutAudit(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	ensure(t, a.runCut(t, task))
	link := a.accessLink(t, a.grant.ID, a.job.ID)
	basis := a.db.Client.HcmPerGrantBasis.Query().Where(gb.AccessLinkID(link.ID)).OnlyX(a.ctx)
	require.Equal(t, link.EndedAt, basis.EndAt)
	a.assertCutAudit(t, task, fmt.Sprintf("ACCESS_LINK:%d:%d", link.ID, link.Version))
	a.assertCutAudit(t, task, fmt.Sprintf("GRANT_BASIS:%d:%d", basis.ID, basis.Version))
}

// assertCutAudit 指令、修订、版本、命令和不可变事件必须同源。
func (a *formalExit52) assertCutAudit(t *testing.T, task *ent.HcmPerDelivery, ref string) {
	t.Helper()
	event := a.db.Client.HcmEvent.Query().Where(ev.TenantID(task.TenantID), ev.BookID(task.BookID), ev.CommandID(task.CommandID)).OnlyX(a.ctx)
	change := a.db.Client.HcmPerChange.Query().Where(ch.AfterRef(ref)).OnlyX(a.ctx)
	require.Equal(t, task.CommandID, change.CommandID)
	require.Equal(t, task.RevisionID, change.RevisionID)
	require.Equal(t, event.ID, change.EventID)
	require.Equal(t, fmt.Sprintf("%s:%d:%d", change.ObjectKind, change.ObjectID, change.ObjectVersion-1), *change.BeforeRef)
}

// TestPERExitCutSharedAudit 同一原件的两个未来结束来源仅收紧离职工作，并记录真实发生的依据变化。
func TestPERExitCutSharedAudit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	grant := x.jobGrant(t, first.PersonID, first.ID, second.ID)
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	a.issue52(t)
	f := &futureCut{a: a, grant: grant, link: x.accessLink(t, grant.ID, first.ID)}
	cut, task, future := f.scheduleTask(t)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	// 原件和另一份工作仍按原预约结束。
	other := x.accessLink(t, grant.ID, second.ID)
	basis := x.db.Client.HcmPerGrantBasis.Query().Where(gb.AccessLinkID(f.link.ID)).OnlyX(x.ctx)
	require.Equal(t, x.db.Client.HcmPerExitCurrent.GetX(x.ctx, cut.ID).CutAt, basis.EndAt)
	require.True(t, x.db.Client.HcmPerGrantBasis.Query().Where(gb.AccessLinkID(other.ID)).OnlyX(x.ctx).EndAt.Equal(future))
	require.True(t, x.db.Client.HcmDirectGrant.GetX(x.ctx, grant.ID).RevokedAt.Equal(future))
	a.assertCutAudit(t, task, fmt.Sprintf("GRANT_BASIS:%d:%d", basis.ID, basis.Version))
}
