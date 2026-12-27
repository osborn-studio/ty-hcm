// 验证审批、实到仓储和执行使用同一原单的持久化状态与事实。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042ApprovedVisit 从实际终审结果经正式入口登记报到及亲验，交回原执行并重放。
func TestPER0042ApprovedVisit(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	day := a.before.BusinessDate.Format(time.DateOnly)
	// 原经办只在审批范围外接受到岗资格，报到与亲验仍由本店查验人签署。
	perDirect(t, a.fixture, a.account, "execute")
	report := a.arrivalRow42(t, a.officerArrival42(t, "report", a.reportBody42(day, "31")))
	require.Equal(t, "REPORT", report.Kind)
	// 亲验以报到记录为依据，不重写计划或审批。
	check := a.arrivalRow42(t, a.officerArrival42(t, "inspect", object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": fmt.Sprint(report.ID),
		"expectedVersion": fmt.Sprint(a.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": "req-inspect-0016"}))
	require.Equal(t, "INSPECT", check.Kind)
	require.Equal(t, report.ID, *check.PriorID)
	a.applyOnce16(t)
	a.checkConfirmation42(t, report, check)
}

// arrivalWrite42 从登录、当前批准和实际绑定装配仓储输入，不手改审批状态。
func (a *registeredExecution) arrivalWrite42(t *testing.T) data.ArrivalWrite {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	u := configActor11(t, a.officer).User
	actor := roles.Actor{TenantID: u.TenantID, UserID: u.UserID, MembershipID: u.MembershipID, BookID: u.BookID,
		Epoch: u.Epoch, SelectionEnabled: u.SelectionEnabled, Choice: u.Choice}
	d := db.HcmPerDocket.GetX(ctx, a.docket.ID)
	require.Equal(t, "ARRIVAL", d.Stage)
	// 指令、门店与实际查验身份均来自原账套。
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute"), hcmdirectgrant.UserID(int64(u.UserID))).OnlyX(ctx)
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).OnlyX(ctx)
	zone, day, at := a.arrivalMoment42(t, d.BookID, g.BindingID)
	return data.ArrivalWrite{Session: actor, Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID,
		Subject: d.SubjectKey, Case: d.CaseID, Revision: d.RevisionID, Expected: d.Version, Member: g.MembershipID, Binding: g.BindingID,
		Actor: db.HcmPersonBinding.GetX(ctx, g.BindingID).PersonKey, Source: 31, Basis: e.InputDigest,
		Actual: day, Zone: zone, At: at}
}

// arrivalMoment42 以绑定生效时刻固定记录时刻，并按账套时区推导业务日，不依赖本机时区或当前钟点。
func (a *registeredExecution) arrivalMoment42(t *testing.T, bookID, bindingID int64) (string, string, time.Time) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	b := db.HcmPersonBinding.GetX(ctx, bindingID)
	zone := db.HcmBook.GetX(ctx, bookID).TimeZone
	loc, err := time.LoadLocation(zone)
	require.NoError(t, err)
	require.False(t, b.BoundAt.IsZero())
	at := b.BoundAt.UTC().Add(time.Minute)
	return zone, at.In(loc).Format(time.DateOnly), at
}

// append42 在独立事务内受理当前事实和原单版本。
func (a *registeredExecution) append42(t *testing.T, w data.ArrivalWrite) *ent.HcmPerArrival {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 重验场景复用正式亲验动作名，仍由报到仓储落库。
	w.Command = tx.HcmCommand.Create().SetTenantID(w.Tenant).SetBookID(w.Book).SetActorKey(w.Actor).SetActionCode("PER_ARRIVAL_INSPECT").
		SetObjectKey(w.Subject).SetRequestKey(rand.Text()).SetRequestDigest(w.Basis).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").SaveX(ctx).ID
	row, err := data.AppendArrival(ctx, tx, w)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return row
}

// officerArrival42 由本店独立查验人发起报到或亲验，返回原回执。
func (a *registeredExecution) officerArrival42(t *testing.T, action string, in object) object {
	t.Helper()
	code, out := postAs42(t, a.officer, action, in)
	require.Equal(t, 200, code, out)
	return out
}

// checkConfirmation42 确认只能由本次执行命令写入，重试不产生第二次确认。
func (a *registeredExecution) checkConfirmation42(t *testing.T, report, check *ent.HcmPerArrival) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(report.RevisionID)).OnlyX(ctx)
	c := db.HcmPerArrivalCheck.Query().Where(hcmperarrivalcheck.RevisionID(report.RevisionID)).OnlyX(ctx)
	require.Equal(t, "CONFIRMED", c.State)
	require.Equal(t, e.ID, c.EntryExecID)
	require.Equal(t, report.ID, c.ArrivalID)
	require.NotNil(t, c.InspectionID)
	require.Equal(t, check.ID, *c.InspectionID)
	require.Equal(t, "PER_DISPATCH", db.HcmCommand.GetX(ctx, c.CommandID).ActionCode)
}
